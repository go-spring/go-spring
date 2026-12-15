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
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"time"

	"go-spring.org/stdlib/errutil"
	"golang.org/x/oauth2"
)

var (
	errNoAuthEndpoint = errutil.Explain(nil, "oauth2-client: the provider has no authorization endpoint (set authorization-uri or a discoverable issuer-uri)")
	errNoDeviceAuth   = errutil.Explain(nil, "oauth2-client: the provider has no device authorization endpoint (set device-auth-uri or a discoverable issuer-uri)")
	errNoRedirectURI  = errutil.Explain(nil, "oauth2-client: authorization_code needs the registration's redirect-uri")
)

// Authorization is one pending authorization_code attempt: the URL to send
// the user to, and the two secrets that bind the redirect to the token request
// that follows it. The state defends the callback against CSRF (the caller
// compares it on the way back), the verifier completes the PKCE challenge
// carried in the URL (Exchange reveals it when redeeming the code). It is
// created by Client.BeginAuthorization — never assembled by hand, since a
// URL without its verifier cannot be redeemed.
type Authorization struct {
	// URL is the authorization endpoint request to redirect the user to. It
	// carries the client_id, redirect_uri, scope, state and an S256
	// code_challenge.
	URL string

	// State is the opaque value the authorization server echoes back to the
	// redirect_uri; match it with MatchesState before trusting a callback.
	State string

	// Verifier is the PKCE code verifier for this attempt, in the format
	// RFC 7636 §4.1 recommends (43 octets, URL-safe).
	Verifier string
}

// MatchesState reports whether state — the value the authorization server
// echoed to the redirect_uri — is this attempt's state, in constant time.
func (a *Authorization) MatchesState(state string) bool {
	return subtle.ConstantTimeCompare([]byte(a.State), []byte(state)) == 1
}

// BeginAuthorization starts the authorization_code flow for a user: it
// returns the redirect to send them to, protected by PKCE (S256) and a fresh
// state. scopes, when given, replaces the registration's default scopes for
// this attempt. The attempt lives for one redirect; keep it (its State and
// Verifier) on the caller's side — typically the session — until the callback
// arrives, verify the state, then Exchange the code.
func (c *Client) BeginAuthorization(scopes ...string) (*Authorization, error) {
	if c.reg.RedirectURI == "" {
		return nil, errNoRedirectURI
	}
	if c.oauth.Endpoint.AuthURL == "" {
		return nil, errNoAuthEndpoint
	}
	state, err := randomURLSafe(16)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-client: generate state")
	}
	verifier := oauth2.GenerateVerifier()
	cfg := c.oauth
	if len(scopes) > 0 {
		cfg.Scopes = scopes
	}
	return &Authorization{
		URL:      cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)),
		State:    state,
		Verifier: verifier,
	}, nil
}

// Exchange redeems the authorization code the redirect_uri received for a
// token, proving the PKCE verifier of the attempt that started it. The code
// is single-use and short-lived; call this as soon as the callback lands.
// ctx bounds the token-endpoint round trip.
func (c *Client) Exchange(ctx context.Context, a *Authorization, code string) (*oauth2.Token, error) {
	opts := []oauth2.AuthCodeOption{oauth2.VerifierOption(a.Verifier)}
	opts = append(opts, paramOptions(c.reg.TokenParams)...)
	return c.oauth.Exchange(c.provider.tokenContext(ctx), code, opts...)
}

// Refresh redeems a refresh token (issued by a previous authorization_code or
// device-grant Exchange) for a fresh access token, through the provider's
// governed token endpoint. The new token carries a rotated refresh token when
// the issuer rotates; replace the stored one with it.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (*oauth2.Token, error) {
	// An expired token holding only the refresh token makes the library take
	// its refresh path on the first call.
	return c.oauth.TokenSource(c.provider.tokenContext(ctx), &oauth2.Token{
		RefreshToken: refreshToken,
		Expiry:       time.Now().Add(-time.Hour),
	}).Token()
}

// DeviceAuth starts the device authorization grant (RFC 8628) for a user on a
// device that cannot hold a secret nor open a browser: it returns the user
// code to show and the verification URI to open. Poll the result with
// DeviceAccessToken. scopes, when given, replaces the registration's default
// scopes.
func (c *Client) DeviceAuth(ctx context.Context, scopes ...string) (*oauth2.DeviceAuthResponse, error) {
	if c.oauth.Endpoint.DeviceAuthURL == "" {
		return nil, errNoDeviceAuth
	}
	cfg := c.oauth
	if len(scopes) > 0 {
		cfg.Scopes = scopes
	}
	return cfg.DeviceAuth(c.provider.tokenContext(ctx), paramOptions(c.reg.TokenParams)...)
}

// DeviceAccessToken waits for the outcome of a device authorization: it polls
// the token endpoint at da.Interval seconds until the user approves, and
// returns their token. It blocks — bound it with ctx — and ends early with an
// *oauth2.RetrieveError when the user declines ("access_denied") or the device
// code expires ("expired_token").
func (c *Client) DeviceAccessToken(ctx context.Context, da *oauth2.DeviceAuthResponse) (*oauth2.Token, error) {
	return c.oauth.DeviceAccessToken(c.provider.tokenContext(ctx), da, paramOptions(c.reg.TokenParams)...)
}

// paramOptions turns the registration's token-params into token-endpoint
// options, which is how x/oauth2 carries extra parameters on a grant.
func paramOptions(m map[string]string) []oauth2.AuthCodeOption {
	if len(m) == 0 {
		return nil
	}
	opts := make([]oauth2.AuthCodeOption, 0, len(m))
	for k, v := range m {
		opts = append(opts, oauth2.SetAuthURLParam(k, v))
	}
	return opts
}

// randomURLSafe returns n random bytes, URL-safe base64 encoded.
func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
