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
package StarterOAuth2ResourceServer

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// OpaqueConfig binds one opaque-token resource-server entry under
// spring.security.oauth2.resourceserver.opaque-token.<name>. Opaque access
// tokens carry no claims of their own: every one is taken back to the
// authorization server's introspection endpoint (RFC 7662), which vouches for
// it or reports it inactive. The caller authenticates at that endpoint as an
// OAuth2 client that the authorization server trusts to ask.
type OpaqueConfig struct {
	// IntrospectionURI is the authorization server's RFC 7662 introspection
	// endpoint.
	IntrospectionURI string `value:"${introspection-uri}" expr:"$ != ''"`

	// ClientID identifies this resource server to the introspection endpoint.
	ClientID string `value:"${client-id}" expr:"$ != ''"`

	// ClientSecret authenticates this resource server at the introspection
	// endpoint. Empty sends the client_id in the request body only.
	ClientSecret string `value:"${client-secret:=}"`

	// ClientAuthMethod selects how the client authenticates there: "basic"
	// (HTTP Basic, the default when a secret is set), "post" (credentials in
	// the request body), or "none" (client_id only). Without a secret it is
	// always "none".
	ClientAuthMethod string `value:"${client-auth-method:=basic}"`

	// Audiences, when non-empty, is the set of acceptable "aud" values in the
	// introspection response; a token is accepted if it carries at least one
	// of them. Empty disables audience checking.
	Audiences []string `value:"${audiences:=}"`

	// SubjectClaim is the introspection member carrying the subject. Default
	// "sub".
	SubjectClaim string `value:"${subject-claim:=sub}"`

	// ScopeClaim is the member carrying granted scopes; its value may be a
	// space-delimited string or a JSON array. Default "scope".
	ScopeClaim string `value:"${scope-claim:=scope}"`

	// RolesClaim is the member carrying granted roles; its value may be a
	// space-delimited string or a JSON array. Default "roles".
	RolesClaim string `value:"${roles-claim:=roles}"`

	// CacheTTL bounds how long a positive introspection is reused for the same
	// token before the endpoint is asked again. 0 (the default) asks on every
	// request — the safe choice: a revoked token is refused as soon as the
	// authorization server says so. Set it (well under the access-token TTL)
	// to trade that freshness for fewer round trips. Negative answers are
	// never cached.
	CacheTTL time.Duration `value:"${cache-ttl:=0}"`

	// Timeout bounds each introspection round trip. It is on the request path,
	// so keep it small.
	Timeout time.Duration `value:"${timeout:=3s}"`

	// TLS configures the certificate surface for calls to the introspection
	// endpoint: a CA bundle (tls.ca-file) for a private issuer, the expected
	// peer name (tls.server-name) and an insecure escape hatch. Off by default.
	TLS security.TLSConfig `value:"${tls}"`
}

var (
	errIntrospectionFailed = errors.New("oauth2-resourceserver: introspection endpoint unavailable")
	errTokenInactive       = errutil.Explain(security.ErrUnauthenticated, "oauth2-resourceserver: token is not active")
)

// OpaqueValidator verifies opaque bearer tokens through RFC 7662
// introspection. It implements security.TokenValidator and is contributed as
// a named bean under spring.security.oauth2.resourceserver.opaque-token.<name>,
// beside the JWT validators, so one application can accept both token formats
// on different routes (or compose both behind one chain).
type OpaqueValidator struct {
	cfg     OpaqueConfig
	client  *http.Client
	style   authStyle
	cacheMu sync.Mutex
	cache   map[[32]byte]cachedIntrospection
}

type cachedIntrospection struct {
	auth      *security.Authentication
	expiresAt time.Time
}

// maxIntrospectionCache bounds the per-validator cache so a flood of distinct
// tokens (each a cache miss) cannot grow it without limit.
const maxIntrospectionCache = 4096

// newOpaqueValidator builds the validator. The introspection endpoint is not
// contacted here — a resource server must be able to start while the
// authorization server is briefly unavailable — so misconfiguration surfaces
// on the first request, as an introspection error.
func newOpaqueValidator(c OpaqueConfig) (*OpaqueValidator, error) {
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: tls")
	}
	// Claim names and the timeout default here, not only in the property
	// tags, so a validator built directly (a test, a hand-assembled app)
	// behaves like a bound one.
	if c.SubjectClaim == "" {
		c.SubjectClaim = "sub"
	}
	if c.ScopeClaim == "" {
		c.ScopeClaim = "scope"
	}
	if c.RolesClaim == "" {
		c.RolesClaim = "roles"
	}
	if c.Timeout <= 0 {
		c.Timeout = 3 * time.Second
	}
	v := &OpaqueValidator{cfg: c, client: &http.Client{Timeout: c.Timeout}, cache: map[[32]byte]cachedIntrospection{}}
	if tlsCfg != nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = tlsCfg
		v.client.Transport = tr
	}
	switch {
	case c.ClientSecret == "" || c.ClientAuthMethod == "none":
		v.style = authStyleNone
	case c.ClientAuthMethod == "post":
		v.style = authStylePost
	default: // basic, the RFC 7662 default for a confidential client
		v.style = authStyleHeader
	}
	return v, nil
}

// Validate resolves an opaque token to the identity the authorization server
// vouches for. It implements security.TokenValidator: any token the endpoint
// does not report active, and any endpoint failure, is an error.
func (v *OpaqueValidator) Validate(ctx context.Context, token string) (*security.Authentication, error) {
	if a := v.cached(token); a != nil {
		return a, nil
	}
	intro, err := v.introspect(ctx, token)
	if err != nil {
		return nil, err
	}
	if active, _ := intro["active"].(bool); !active {
		return nil, errTokenInactive
	}
	if len(v.cfg.Audiences) > 0 && !audienceAcceptedIn(intro["aud"], v.cfg.Audiences) {
		return nil, errAudience
	}

	subject, _ := intro[v.cfg.SubjectClaim].(string)
	authorities := append(claimStrings(intro[v.cfg.ScopeClaim]), claimStrings(intro[v.cfg.RolesClaim])...)

	a := &security.Authentication{
		Principal:     security.Principal{Subject: subject, Claims: intro},
		Token:         token,
		Authenticated: true,
		Authorities:   authorities,
	}
	v.remember(token, a)
	return a, nil
}

// introspect performs the RFC 7662 request. The token goes in the body, never
// in the URL, so it stays out of access logs.
func (v *OpaqueValidator) introspect(ctx context.Context, token string) (map[string]any, error) {
	form := url.Values{"token": {token}, "token_type_hint": {"access_token"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.cfg.IntrospectionURI, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: build introspection request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	switch v.style {
	case authStyleHeader:
		req.SetBasicAuth(url.QueryEscape(v.cfg.ClientID), url.QueryEscape(v.cfg.ClientSecret))
	case authStylePost:
		form.Set("client_id", v.cfg.ClientID)
		form.Set("client_secret", v.cfg.ClientSecret)
	default:
		form.Set("client_id", v.cfg.ClientID)
	}
	req.Body = io.NopCloser(strings.NewReader(form.Encode()))
	req.ContentLength = int64(len(form.Encode()))
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, errutil.Explain(errIntrospectionFailed, "oauth2-resourceserver: call %s", v.cfg.IntrospectionURI)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		// A 401 is this client not being trusted to ask; say so distinctly.
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, errutil.Explain(errIntrospectionFailed, "oauth2-resourceserver: introspection endpoint rejected client %q (status %d)", v.cfg.ClientID, resp.StatusCode)
		}
		return nil, errutil.Explain(errIntrospectionFailed, "oauth2-resourceserver: introspection endpoint answered status %d", resp.StatusCode)
	}
	var intro map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&intro); err != nil {
		return nil, errutil.Explain(errIntrospectionFailed, "oauth2-resourceserver: decode introspection response")
	}
	return intro, nil
}

type authStyle int

const (
	authStyleHeader authStyle = iota
	authStylePost
	authStyleNone
)

// cached returns a remembered positive introspection for token, or nil.
func (v *OpaqueValidator) cached(token string) *security.Authentication {
	if v.cfg.CacheTTL <= 0 {
		return nil
	}
	key := sha256.Sum256([]byte(token))
	v.cacheMu.Lock()
	defer v.cacheMu.Unlock()
	c, ok := v.cache[key]
	if !ok {
		return nil
	}
	if time.Now().After(c.expiresAt) {
		delete(v.cache, key)
		return nil
	}
	// Each caller gets its own copy: the claims map is handed out as the
	// Authentication's Claims and must not be shared between requests.
	return cloneAuth(c.auth)
}

// remember stores a positive introspection for token, sweeping expired
// entries as it goes and never growing past maxIntrospectionCache.
func (v *OpaqueValidator) remember(token string, a *security.Authentication) {
	if v.cfg.CacheTTL <= 0 {
		return
	}
	key := sha256.Sum256([]byte(token))
	v.cacheMu.Lock()
	defer v.cacheMu.Unlock()
	now := time.Now()
	for k, c := range v.cache {
		if now.After(c.expiresAt) {
			delete(v.cache, k)
		}
	}
	if len(v.cache) >= maxIntrospectionCache {
		return
	}
	// Share nothing mutable between callers: the claims map is handed out as
	// the Authentication's Claims.
	v.cache[key] = cachedIntrospection{auth: cloneAuth(a), expiresAt: now.Add(v.cfg.CacheTTL)}
}

func cloneAuth(a *security.Authentication) *security.Authentication {
	claims := make(map[string]any, len(a.Principal.Claims))
	for k, v := range a.Principal.Claims {
		claims[k] = v
	}
	return &security.Authentication{
		Principal:     security.Principal{Subject: a.Principal.Subject, Claims: claims},
		Token:         a.Token,
		Authenticated: a.Authenticated,
		Authorities:   append([]string(nil), a.Authorities...),
	}
}

// audienceAcceptedIn reports whether an introspection "aud" member (a string
// or an array) carries at least one of the wanted audiences.
func audienceAcceptedIn(aud any, want []string) bool {
	for _, got := range claimStrings(aud) {
		if contains(want, got) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

var _ security.TokenValidator = (*OpaqueValidator)(nil)
