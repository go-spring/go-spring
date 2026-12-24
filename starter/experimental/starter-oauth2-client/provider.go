/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package StarterOAuth2Client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"golang.org/x/oauth2"
)

// Provider is one authorization server as this process sees it: its issuer,
// its endpoints, and the governed HTTP client every call to those endpoints
// goes through. It is a bean named after its entry under
// spring.security.oauth2.client.provider.<id>, and registrations refer to it
// by that name.
type Provider struct {
	id       string
	issuer   string
	endpoint oauth2.Endpoint
	// userInfoURI is the OIDC UserInfo endpoint, filled by discovery or
	// configured explicitly; "" when the provider declares none.
	userInfoURI string

	// client is the transport for the provider's own endpoints (token,
	// device-authorization): traced and run under the resilience executor, so
	// an issuer outage trips the breaker instead of every caller's request.
	client *http.Client
	// tokenCtx carries client under the oauth2.HTTPClient key: it is what the
	// oauth2 library reads to reach a token endpoint.
	tokenCtx context.Context
	closer   io.Closer
}

// newProvider resolves the endpoints — through discovery when an issuer-uri is
// configured — and builds the governed endpoint client. runtime is the
// governance plane the endpoint executor is read from; nil leaves the
// endpoints unprotected (a standalone call).
func newProvider(id string, c ProviderConfig, runtime *outbound.Runtime) (*Provider, error) {
	if err := c.Validate(); err != nil {
		return nil, errutil.Explain(err, "oauth2-client: provider %q", id)
	}
	p := &Provider{
		id:     id,
		issuer: c.IssuerURI,
		endpoint: oauth2.Endpoint{
			AuthURL:       c.AuthorizationURI,
			TokenURL:      c.TokenURI,
			DeviceAuthURL: c.DeviceAuthURI,
		},
		userInfoURI: c.UserInfoURI,
	}

	if c.IssuerURI != "" {
		if err := p.discover(c); err != nil {
			return nil, errutil.Explain(err, "oauth2-client: provider %q", id)
		}
	}
	if p.endpoint.TokenURL == "" {
		return nil, errutil.Explain(nil, "oauth2-client: provider %q has no token endpoint (set token-uri or a discoverable issuer-uri)", id)
	}

	base, err := otelTransport(c.TLS)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-client: provider %q", id)
	}
	// Govern provider endpoints under their own prefix so a provider and a
	// registration that happen to share a name never share a breaker.
	service := label.ServiceLabel("oauth2-provider", id)
	exec := executorFor(runtime, service, resilience.TimeoutRetry{})
	rt := resilience.NewRoundTripper(base, exec, service, nil)
	p.client = &http.Client{Transport: rt}
	p.tokenCtx = context.WithValue(log.RootFields(), oauth2.HTTPClient, p.client)
	if closer, ok := rt.(io.Closer); ok {
		p.closer = closer
	}
	return p, nil
}

// discover fetches the issuer's metadata document — the OIDC discovery
// document first, then the RFC 8414 authorization-server metadata document —
// and fills in every endpoint left empty. Per OIDC, the document's "issuer"
// must equal the issuer identifier that was asked for.
func (p *Provider) discover(c ProviderConfig) error {
	issuer := strings.TrimSuffix(c.IssuerURI, "/")
	client, err := c.fetchClient()
	if err != nil {
		return err
	}
	doc, err := fetchMetadata(issuer+"/.well-known/openid-configuration", client)
	if err != nil {
		doc, err = fetchMetadata(issuer+"/.well-known/oauth-authorization-server", client)
		if err != nil {
			return errutil.Explain(err, "issuer %s publishes no discovery document", issuer)
		}
	}
	if got := strings.TrimSuffix(doc.issuer, "/"); got != issuer {
		return errutil.Explain(nil, "discovery document for %s advertises issuer %q", issuer, doc.issuer)
	}
	if p.endpoint.AuthURL == "" {
		p.endpoint.AuthURL = doc.authorizationURI
	}
	if p.endpoint.TokenURL == "" {
		p.endpoint.TokenURL = doc.tokenURI
	}
	if p.endpoint.DeviceAuthURL == "" {
		p.endpoint.DeviceAuthURL = doc.deviceAuthURI
	}
	if p.userInfoURI == "" {
		p.userInfoURI = doc.userInfoURI
	}
	return nil
}

type issuerMetadata struct {
	issuer           string
	authorizationURI string
	tokenURI         string
	deviceAuthURI    string
	userInfoURI      string
}

func fetchMetadata(url string, client *http.Client) (issuerMetadata, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return issuerMetadata{}, errutil.Explain(err, "build discovery request")
	}
	resp, err := client.Do(req)
	if err != nil {
		return issuerMetadata{}, errutil.Explain(err, "fetch discovery document %s", url)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return issuerMetadata{}, errutil.Explain(nil, "fetch discovery document %s: status %d", url, resp.StatusCode)
	}
	var doc struct {
		Issuer        string `json:"issuer"`
		AuthEndpoint  string `json:"authorization_endpoint"`
		TokenEndpoint string `json:"token_endpoint"`
		DeviceAuth    string `json:"device_authorization_endpoint"`
		UserInfo      string `json:"userinfo_endpoint"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return issuerMetadata{}, errutil.Explain(err, "decode discovery document %s", url)
	}
	return issuerMetadata{
		issuer:           doc.Issuer,
		authorizationURI: doc.AuthEndpoint,
		tokenURI:         doc.TokenEndpoint,
		deviceAuthURI:    doc.DeviceAuth,
		userInfoURI:      doc.UserInfo,
	}, nil
}

// fetchClient builds the plain client for the one startup discovery fetch.
func (c ProviderConfig) fetchClient() (*http.Client, error) {
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-client: tls")
	}
	client := &http.Client{Timeout: c.DiscoveryTimeout}
	if tlsCfg != nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = tlsCfg
		client.Transport = tr
	}
	return client, nil
}

// otelTransport returns the base transport for outbound HTTP calls: the
// default transport with the entry's TLS settings, emitting client spans
// through the OTel globals that starter-otel installs (no-ops without it).
func otelTransport(tlsConfig security.TLSConfig) (http.RoundTripper, error) {
	tlsCfg, err := tlsConfig.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "tls")
	}
	base := http.DefaultTransport
	if tlsCfg != nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = tlsCfg
		base = tr
	}
	return otelhttp.NewTransport(base), nil
}

// ID returns the provider's entry name, as referenced by a registration's
// provider key.
func (p *Provider) ID() string { return p.id }

// Issuer returns the provider's issuer identifier, or "" when it was declared
// by endpoints only.
func (p *Provider) Issuer() string { return p.issuer }

// UserInfoURI returns the OIDC UserInfo endpoint, or "" when the provider
// declares none.
func (p *Provider) UserInfoURI() string { return p.userInfoURI }

// UserInfo asks the OIDC UserInfo endpoint about the holder of accessToken
// and returns its claims. The call goes through the provider's governed client.
func (p *Provider) UserInfo(ctx context.Context, accessToken string) (map[string]any, error) {
	if p.userInfoURI == "" {
		return nil, errutil.Explain(nil, "oauth2-client: provider %q has no userinfo endpoint (set user-info-uri or a discoverable issuer-uri)", p.id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.userInfoURI, nil)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-client: build userinfo request")
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-client: call userinfo %s", p.userInfoURI)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errutil.Explain(nil, "oauth2-client: userinfo %s answered status %d", p.userInfoURI, resp.StatusCode)
	}
	var claims map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&claims); err != nil {
		return nil, errutil.Explain(err, "oauth2-client: decode userinfo response")
	}
	return claims, nil
}

// Endpoint returns the provider's resolved endpoints.
func (p *Provider) Endpoint() oauth2.Endpoint { return p.endpoint }

// tokenContext returns ctx carrying the provider's endpoint client under the
// oauth2.HTTPClient key, so the oauth2 library reaches the token endpoint
// through it: traced, and under the provider's resilience policy.
func (p *Provider) tokenContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, p.client)
}

// close releases the executor behind the endpoint client.
func (p *Provider) close() error {
	if p.closer != nil {
		return p.closer.Close()
	}
	return nil
}
