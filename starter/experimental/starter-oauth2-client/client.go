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
	"io"
	"net/http"
	"net/url"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// Client is this application's registration at one provider — one bean per
// spring.security.oauth2.client.registration.<id> entry, named after the entry.
// The grant is a method on the client, not a kind of client:
//
//   - the application's own identity — Token, TokenSource, HTTPClient and
//     Transport — uses the client_credentials grant and holds one cached token
//     for the whole process. A public client (no client-secret) has none.
//   - a user's delegated identity — BeginAuthorization / Exchange / Refresh /
//     DeviceAuth — runs the authorization_code (PKCE by construction) and
//     device grants per user. The client never stores a user's token: whose
//     token it is belongs to the caller (a session, a per-user store).
//
// Client implements oauth2.TokenSource for the application's identity, so it
// drops into anything expecting one (grpc's oauth2 credentials, an
// oauth2.Transport of the caller's own).
type Client struct {
	id       string
	reg      RegistrationConfig
	provider *Provider
	oauth    oauth2.Config // the identity + endpoints every grant is run with

	// app is the application's own token source and the bearer client built
	// on it; both nil for a public client. closer releases the resilience
	// round tripper beneath http.Transport (which is an *oauth2.Transport and
	// does not forward Close).
	app    *TokenSource
	http   *http.Client
	closer io.Closer
}

// newClient assembles the client. runtime is the governance plane the
// transports' executors are read from; a nil runtime yields unprotected
// transports, which is what a standalone (non-container) call gets.
func newClient(ctx context.Context, id string, c RegistrationConfig, p *Provider, runtime *outbound.Runtime) (*Client, error) {
	log.Debug(ctx, log.TagAppDef, "creating oauth2 client", func() []log.Field {
		return []log.Field{
			log.String("registration", id),
			log.String("provider", p.ID()),
			log.String("client_id", c.ClientID),
			log.String("token_url", p.endpoint.TokenURL),
			log.Bool("public", c.ClientSecret == ""),
		}
	})

	cl := &Client{id: id, reg: c, provider: p}
	endpoint := p.endpoint
	endpoint.AuthStyle = c.authStyle()
	cl.oauth = oauth2.Config{
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		Endpoint:     endpoint,
		RedirectURL:  c.RedirectURI,
		Scopes:       c.Scopes,
	}
	if c.ClientSecret == "" {
		return cl, nil
	}

	// The application's own token: one cached token per registration, minted
	// through the provider's governed endpoint client and refreshed on expiry.
	cl.app = &TokenSource{src: (&clientcredentials.Config{
		ClientID:       c.ClientID,
		ClientSecret:   c.ClientSecret,
		TokenURL:       p.endpoint.TokenURL,
		Scopes:         c.Scopes,
		AuthStyle:      c.authStyle(),
		EndpointParams: tokenParams(c.TokenParams),
	}).TokenSource(p.tokenCtx)}

	// Business calls: bearer token attached first, then resilience, then the
	// traced base — so the token is already on the request when the resilience
	// layer runs and each protected retry is a complete request. No
	// http.Client.Timeout: the call's budget is the governance plane's.
	base, err := otelTransport(security.TLSConfig{})
	if err != nil {
		return nil, err
	}
	service := label.ServiceLabel("oauth2", id)
	exec := executorFor(runtime, service, c.TimeoutRetry)
	var prop traffic.Propagator
	if runtime != nil {
		prop = runtime.Traffic
	}
	rt := resilience.NewRoundTripper(base, exec, service, prop, nil)
	if closer, ok := rt.(io.Closer); ok {
		cl.closer = closer
	}
	cl.http = &http.Client{Transport: &oauth2.Transport{
		Source: cl.app,
		Base:   rt,
	}}
	return cl, nil
}

// executorFor reads an executor off the governance plane. A nil runtime (a
// standalone call) yields nil, which leaves the transport unprotected — the
// same behavior a governance-off document produces.
func executorFor(runtime *outbound.Runtime, service string, def resilience.TimeoutRetry) chain.Executor {
	if runtime == nil {
		return nil
	}
	return runtime.ExecutorFor("oauth2", service, nil, def)
}

func tokenParams(m map[string]string) url.Values {
	if len(m) == 0 {
		return nil
	}
	v := make(url.Values, len(m))
	for k, val := range m {
		v.Set(k, val)
	}
	return v
}

// ID returns the registration's entry name.
func (c *Client) ID() string { return c.id }

// Provider returns the provider the client is registered at.
func (c *Client) Provider() *Provider { return c.provider }

// Public reports whether the client holds no secret. It then has no
// client-credentials token source, and its authorization_code flow must be
// protected by PKCE — which BeginAuthorization always does.
func (c *Client) Public() bool { return c.reg.ClientSecret == "" }

// Token returns a valid token for the application's own identity (the
// client_credentials grant), fetching it lazily on the first call and
// refreshing it once expired. It implements oauth2.TokenSource; for a public
// client it returns errPublicClient.
func (c *Client) Token() (*oauth2.Token, error) {
	if c.app == nil {
		return nil, errPublicClient
	}
	return c.app.Token()
}

// TokenSource returns the application's token source — Token with the
// observation handles of [TokenSource] (Peek/Valid/Expiry) — for callers that
// inject the raw bearer token themselves (gRPC metadata, a WebSocket
// handshake). nil for a public client; check Public first.
func (c *Client) TokenSource() *TokenSource { return c.app }

// HTTPClient returns an *http.Client that attaches the application's bearer
// token to every request and runs each call under the registration's
// resilience policy. nil for a public client; check Public first.
func (c *Client) HTTPClient() *http.Client { return c.http }

// Transport wraps next so every request it carries carries the application's
// bearer token: the authentication layer on its own, for a transport the
// caller assembles elsewhere (a service-discovered route, a custom TLS
// stack). Bearer attachment is the outermost layer, so a retry performed by
// anything beneath it re-sends a complete, authenticated request. For a
// public client it returns a transport that refuses every request.
func (c *Client) Transport(next http.RoundTripper) http.RoundTripper {
	if c.app == nil {
		return publicRoundTripper{}
	}
	return &oauth2.Transport{Source: c.app, Base: next}
}
