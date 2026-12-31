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
	"net/http"
	"net/url"
	"strings"
	"time"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
	"golang.org/x/oauth2"
)

// ProviderConfig binds spring.security.oauth2.client.provider.<id>: what an
// authorization server is and where its endpoints live. Providers are declared
// apart from registrations so that several clients (several client_ids, or one
// client per environment) can point at the same issuer without repeating its
// endpoints, and so an issuer-uri can be resolved through discovery once.
//
// Either issuer-uri or token-uri must be set. With issuer-uri, the discovery
// document fills in every endpoint left empty — an explicitly configured
// endpoint always wins over the discovered one.
type ProviderConfig struct {
	// IssuerURI is the OAuth2/OpenID Connect issuer identifier (e.g.
	// "https://auth.example.com"). At startup the starter fetches its discovery
	// document (/.well-known/openid-configuration, falling back to the
	// RFC 8414 /.well-known/oauth-authorization-server) and takes the
	// authorization, token and device-authorization endpoints from it.
	IssuerURI string `value:"${issuer-uri:=}"`

	// AuthorizationURI is the authorization endpoint, used by the
	// authorization_code flow. Optional when discovery provides it.
	AuthorizationURI string `value:"${authorization-uri:=}"`

	// TokenURI is the token endpoint: where every grant is redeemed. Optional
	// when discovery provides it.
	TokenURI string `value:"${token-uri:=}"`

	// DeviceAuthURI is the device authorization endpoint (RFC 8628). Optional.
	DeviceAuthURI string `value:"${device-auth-uri:=}"`

	// UserInfoURI is the OIDC UserInfo endpoint, which the login flow
	// (RegistrationConfig.LoginPath) queries with the access token to learn
	// who signed in. Optional when discovery provides it; required for login.
	UserInfoURI string `value:"${user-info-uri:=}"`

	// DiscoveryTimeout bounds the startup discovery fetch.
	DiscoveryTimeout time.Duration `value:"${discovery-timeout:=10s}"`

	// TLS configures the certificate surface for calls to the provider's
	// endpoints: a CA bundle (tls.ca-file) for a private issuer, the expected
	// peer name (tls.server-name) and an insecure escape hatch. Off by default.
	TLS security.TLSConfig `value:"${tls}"`
}

// Validate enforces the one cross-field rule: an issuer to discover, or a
// token endpoint to call directly, must be present.
func (c ProviderConfig) Validate() error {
	return errutil.RequireAny("oauth2-client: provider",
		errutil.Field{Name: "issuer-uri", Value: c.IssuerURI},
		errutil.Field{Name: "token-uri", Value: c.TokenURI},
	)
}

// Client authentication methods, as named by
// spring.security.oauth2.client.registration.<id>.client-auth-method.
const (
	// AuthMethodAuto lets the library probe how the token endpoint wants the
	// client credentials sent and cache the answer. The default.
	AuthMethodAuto = "auto"

	// AuthMethodBasic sends the credentials in an HTTP Basic auth header
	// (RFC 6749 §2.3.1).
	AuthMethodBasic = "basic"

	// AuthMethodPost sends the credentials in the request body
	// (RFC 6749 §2.3.1).
	AuthMethodPost = "post"

	// AuthMethodNone is a public client: no secret is sent at all. The
	// client authenticates by client_id only, so the authorization_code flow
	// must then be protected by PKCE.
	AuthMethodNone = "none"
)

// RegistrationConfig binds spring.security.oauth2.client.registration.<id>:
// who this application is at one provider. One registration yields one
// *Client, whatever grants it ends up running — the grant is a method on the
// client, not a kind of client.
type RegistrationConfig struct {
	// Provider names the provider entry (spring.security.oauth2.client.
	// provider.<id>) this registration is registered at.
	Provider string `value:"${provider}" expr:"$ != ''"`

	// ClientID is the OAuth2 client identifier issued by the authorization server.
	ClientID string `value:"${client-id}" expr:"$ != ''"`

	// ClientSecret is the OAuth2 client secret. Empty marks a public client
	// (a SPA, a native app, a CLI): it cannot keep a secret, authenticates by
	// client_id only, must use PKCE on the authorization_code flow, and has no
	// client-credentials token (that grant needs the secret).
	ClientSecret string `value:"${client-secret:=}"`

	// ClientAuthMethod selects how the client authenticates at the token
	// endpoint: "auto" (probe and cache, the default), "basic", "post", or
	// "none". Empty and "auto" behave the same; a registration without a
	// secret is always "none".
	ClientAuthMethod string `value:"${client-auth-method:=auto}"`

	// Scopes is the default scope list requested by every grant the client
	// runs; a grant may override it with its own list.
	Scopes []string `value:"${scopes:=}"`

	// RedirectURI is the callback URL registered with the authorization server
	// for the authorization_code flow. Required by BeginAuthorization.
	RedirectURI string `value:"${redirect-uri:=}"`

	// TokenParams carries extra parameters sent to the token endpoint on every
	// request, such as an "audience" (Auth0) or "resource" (Azure AD). Optional.
	TokenParams map[string]string `value:"${token-params:=}"`

	// LoginPath turns this registration into a login provider (OIDC / OAuth2
	// "Sign in with ..."): the starter registers a *LoginHandler bean under
	// the registration id, whose Handler() serves this path (starts the
	// authorization_code + PKCE flow) and the path of redirect-uri (finishes
	// it, storing the user's token and identity in the session). Empty (the
	// default) registers nothing. Needs the provider's userinfo endpoint and,
	// for OIDC, "openid" among the scopes.
	LoginPath string `value:"${login-path:=}"`

	// DefaultTargetURL is where the login flow lands after a successful sign-in
	// when the request it intercepted named no return URL. Default "/".
	DefaultTargetURL string `value:"${default-target-url:=/}"`

	// TLS configures the certificate surface of the business calls this
	// registration's HTTPClient sends. They reach the resource servers and not
	// the provider: a CA bundle (tls.ca-file) for a private resource server, the
	// expected peer name (tls.server-name) and an insecure escape hatch. The
	// provider's own endpoints use the provider entry's tls block. Off by default.
	TLS security.TLSConfig `value:"${tls}"`

	// The embedded [resilience.TimeoutRetry] is this registration's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy a call runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is
	// the "set a sensible default in config, adjust urgently through
	// governance" split. A leg left unset adopts the family's conservative
	// floor for it, field-wise (see [resilience.Conservative]) — no budget
	// leg ever stays open. It applies to the business calls this client's
	// transport sends; the token endpoint itself is governed under the
	// provider's label.
	resilience.TimeoutRetry
}

// Validate is the conf.Validator hook: when login-path is set the registration
// becomes a login provider whose callback is redirect-uri's path, so that URI
// must parse and carry a path.
func (c RegistrationConfig) Validate() error {
	if c.LoginPath == "" {
		return nil
	}
	u, err := url.Parse(c.RedirectURI)
	if err != nil || u.Path == "" {
		return errutil.Explain(err, "oauth2-client: registration needs a redirect-uri with a path to serve as its login callback")
	}
	return nil
}

// authStyle maps the configured client-auth-method to an oauth2.AuthStyle. A
// registration without a secret is a public client and never sends one.
func (c RegistrationConfig) authStyle() oauth2.AuthStyle {
	if c.ClientSecret == "" || c.ClientAuthMethod == AuthMethodNone {
		return oauth2.AuthStyleInParams
	}
	switch c.ClientAuthMethod {
	case AuthMethodBasic:
		return oauth2.AuthStyleInHeader
	case AuthMethodPost:
		return oauth2.AuthStyleInParams
	default: // auto: the library probes and caches how the endpoint wants them
		return oauth2.AuthStyleAutoDetect
	}
}

// LoginConfig binds spring.security.oauth2.client.login: the session the login
// flow (RegistrationConfig.LoginPath) keeps the signed-in user in. It feeds
// the default *session.Manager the starter registers under OnMissingBean; an
// application that builds its own Manager (different cookie, a shared store's
// tuning) displaces it and these keys are ignored.
type LoginConfig struct {
	// CookieName is the session cookie's name. Default "SESSION".
	CookieName string `value:"${cookie-name:=SESSION}"`

	// IdleTimeout is how long a signed-in session may sit idle before it
	// expires (sliding: every request refreshes it). Default 30m.
	IdleTimeout time.Duration `value:"${idle-timeout:=30m}"`

	// Secure marks the cookie so browsers only send it over HTTPS. Off by
	// default; turn it on in production.
	Secure bool `value:"${secure:=false}"`

	// SameSite is the cookie's SameSite policy: "lax" (the default, which lets
	// the IdP's redirect back carry the cookie), "strict" or "none". "none"
	// requires Secure.
	SameSite string `value:"${same-site:=lax}"`
}

// options converts LoginConfig into the session package's Options.
func (c LoginConfig) options() session.Options {
	sameSite := http.SameSiteLaxMode
	switch strings.ToLower(c.SameSite) {
	case "strict":
		sameSite = http.SameSiteStrictMode
	case "none":
		sameSite = http.SameSiteNoneMode
	}
	return session.Options{
		CookieName:  c.CookieName,
		Path:        "/",
		Secure:      c.Secure,
		SameSite:    sameSite,
		IdleTimeout: c.IdleTimeout,
	}
}
