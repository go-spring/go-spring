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
package StarterOAuth2AuthorizationServer

import (
	"slices"
	"time"

	"go-spring.org/stdlib/errutil"
)

// Config binds ${spring.security.oauth2.authorizationserver}: the authorization
// server's token lifetimes, its signing key, and the static set of registered
// clients used by the default [ConfigClientRegistry]. The signing key is shared
// with resource servers by configuration (the same HMAC secret, or the public
// half published at /jwks and advertised through
// /.well-known/oauth-authorization-server), so tokens this server issues verify
// against starter-oauth2-resourceserver.
//
// Exactly one signing source must be set — an HMAC secret, an inline PEM
// private key, or a PEM private key file; [Config.Validate] enforces it at
// binding, since a server that cannot decide how to sign is misconfigured.
type Config struct {
	// Issuer is the "iss" claim stamped on every issued token and the base URL
	// advertised in /.well-known/oauth-authorization-server (RFC 8414). When a
	// resource server pins an issuer, the two must agree. Empty omits the claim
	// and disables the metadata endpoint.
	Issuer string `value:"${issuer:=}"`

	// Algorithm optionally pins the signing algorithm (e.g. "RS256", "HS256",
	// "ES256"). Empty picks a sensible default for the key source: HS256 for an
	// HMAC secret, RS256 for an RSA key, ES256 for an EC key.
	Algorithm string `value:"${algorithm:=}"`

	// Secret is the shared HMAC secret used to sign (and, by resource servers,
	// to verify) HS256/384/512 tokens. Mutually exclusive with the PEM key.
	Secret string `value:"${secret:=}"`

	// PrivateKey is an inline PEM-encoded RSA or ECDSA private key for
	// RS*/ES*/PS* signing. Its public half is published at /jwks. Mutually
	// exclusive with Secret and PrivateKeyFile.
	PrivateKey string `value:"${private-key:=}"`

	// PrivateKeyFile is the path to a PEM private key file; an alternative to
	// PrivateKey. Mutually exclusive with Secret and PrivateKey.
	PrivateKeyFile string `value:"${private-key-file:=}"`

	// KeyID is the "kid" stamped on the token header and published in the JWKS,
	// so a rotating resource server can select the right key. Empty uses "default".
	KeyID string `value:"${key-id:=default}"`

	// AccessTokenTTL is the lifetime of an issued access token.
	AccessTokenTTL time.Duration `value:"${access-token-ttl:=1h}"`

	// RefreshTokenTTL is the lifetime of an issued refresh token.
	RefreshTokenTTL time.Duration `value:"${refresh-token-ttl:=24h}"`

	// CodeTTL is the lifetime of an authorization code; it should be short since
	// the code is redeemed immediately at the token endpoint.
	CodeTTL time.Duration `value:"${code-ttl:=1m}"`

	// Clients maps a client_id to its static registration, backing the default
	// [ConfigClientRegistry]. Ignored when the application provides its own
	// [ClientRegistry] bean (e.g. backed by a database).
	Clients map[string]ClientConfig `value:"${clients:=}"`
}

// Validate is the conf.Validator hook: exactly one signing source must be set.
func (c Config) Validate() error {
	sources := 0
	if c.Secret != "" {
		sources++
	}
	if c.PrivateKey != "" {
		sources++
	}
	if c.PrivateKeyFile != "" {
		sources++
	}
	switch {
	case sources == 0:
		return errNoSigningKey
	case sources > 1:
		return errMultiSigning
	}
	return nil
}

// ClientConfig registers one static OAuth2 client. A confidential client
// authenticates at the token endpoint with Secret; a public client (a SPA or
// native app that cannot keep a secret) sets Public=true, carries no secret,
// and must use PKCE.
type ClientConfig struct {
	// Secret is the confidential client's credential, checked in constant time at
	// /token, /introspect and /revoke. Empty for a public client.
	Secret string `value:"${secret:=}"`

	// Public marks a client that cannot hold a secret. PKCE is then mandatory on
	// the authorization_code flow, since the code is the only thing binding the
	// redirect to the token request.
	Public bool `value:"${public:=false}"`

	// RedirectURIs is the allow-list of exact redirect targets for the
	// authorization_code flow. A request whose redirect_uri is not listed is
	// rejected. Required for authorization_code clients.
	RedirectURIs []string `value:"${redirect-uris:=}"`

	// Scopes is the set of scopes this client may be granted; a request for a
	// scope outside the set is rejected. Empty means "no scope restriction".
	Scopes []string `value:"${scopes:=}"`

	// GrantTypes is the allow-list of grants this client may use
	// ("authorization_code", "client_credentials", "refresh_token"). Empty allows
	// all three.
	GrantTypes []string `value:"${grant-types:=}"`
}

// Validate enforces the two cross-field rules of a client registration, both of
// which would otherwise surface as an authentication failure at request time:
// a confidential client needs a secret, and a client that may run the
// authorization_code flow needs at least one registered redirect URI. Neither
// rule fits a per-field expr.
func (c ClientConfig) Validate() error {
	if !c.Public && c.Secret == "" {
		return errutil.Explain(nil, "oauth2-authorization-server: a confidential client requires a secret")
	}
	if len(c.RedirectURIs) == 0 && (len(c.GrantTypes) == 0 || slices.Contains(c.GrantTypes, grantAuthCode)) {
		return errutil.Explain(nil, "oauth2-authorization-server: authorization_code clients require at least one redirect-uri")
	}
	return nil
}

// registered converts a static config entry into the runtime model.
func (c ClientConfig) registered(id string) RegisteredClient {
	return RegisteredClient{
		ID:           id,
		Secret:       c.Secret,
		Public:       c.Public,
		RedirectURIs: c.RedirectURIs,
		Scopes:       c.Scopes,
		GrantTypes:   c.GrantTypes,
	}
}
