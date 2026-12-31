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
	"errors"
	"time"

	"go-spring.org/cloud/security"
)

var (
	errNoKeySource        = errors.New("oauth2-resourceserver: no verification key source configured (set one of issuer-uri, jwk-set-uri, public-key/public-key-file, secret)")
	errMultipleKeySources = errors.New("oauth2-resourceserver: multiple verification key sources configured (set exactly one of issuer-uri, jwk-set-uri, public-key/public-key-file, secret)")
	errAudience           = errors.New("oauth2-resourceserver: token audience not accepted")
)

// Config configures one JWT resource-server entry bound under
// spring.security.oauth2.resourceserver.jwt.<name>. Exactly one verification
// key source must be configured; [Config.Validate] enforces it at binding,
// since a resource server that cannot decide how to verify a token is
// misconfigured.
//
// Whether a missing bearer token is rejected or passed through is not a
// property of the validator: it belongs to the middleware the entry is
// composed with (e.g. StarterHTTPServer.Authenticate(v, required)).
type Config struct {
	// IssuerURI is the OAuth2/OpenID Connect issuer identifier (e.g.
	// "https://auth.example.com"). At startup the starter fetches its discovery
	// document (/.well-known/openid-configuration, falling back to the
	// RFC 8414 /.well-known/oauth-authorization-server) and reads jwks_uri, so
	// no manual JWKS URL is needed. When set, it is also the expected "iss"
	// claim unless Issuer overrides it.
	IssuerURI string `value:"${issuer-uri:=}"`

	// Issuer, when set, overrides the expected "iss" claim (defaulting to
	// IssuerURI for the issuer-uri source). Empty disables issuer checking
	// for the other key sources.
	Issuer string `value:"${issuer:=}"`

	// JWKSetURI is a remote JWKS (JSON Web Key Set) endpoint, for issuers that
	// publish their keys without a discovery document. Each token's "kid"
	// header selects the key.
	JWKSetURI string `value:"${jwk-set-uri:=}"`

	// PublicKey is an inline PEM-encoded RSA or ECDSA public key for RS*/ES*/PS*
	// verification; the static-provisioning alternative to a remote key set.
	PublicKey string `value:"${public-key:=}"`

	// PublicKeyFile is the path to a PEM-encoded public key file.
	PublicKeyFile string `value:"${public-key-file:=}"`

	// Secret is the shared HMAC secret for HS256/HS384/HS512 verification.
	Secret string `value:"${secret:=}"`

	// Audiences, when non-empty, is the set of acceptable "aud" values; a token
	// is accepted if it carries at least one of them. Empty disables audience
	// checking.
	Audiences []string `value:"${audiences:=}"`

	// Algorithm, when set, pins the single accepted signing algorithm (e.g.
	// "RS256", "HS256", "ES256"). Empty accepts any algorithm compatible with the
	// configured key source (never HMAC for an asymmetric source), which prevents
	// algorithm-confusion downgrades.
	Algorithm string `value:"${algorithm:=}"`

	// JWKSRefresh bounds how long a fetched JWKS is cached before it is fetched
	// again; a token whose "kid" unknown to the cache also triggers a reload (at
	// most once per second), which absorbs key rotation without a restart.
	JWKSRefresh time.Duration `value:"${jwks-refresh:=15m}"`

	// JWKSTimeout bounds each discovery/JWKS HTTP fetch.
	JWKSTimeout time.Duration `value:"${jwks-timeout:=10s}"`

	// ScopeClaim is the claim carrying granted scopes; its value may be a
	// space-delimited string (OAuth2) or a JSON array. Default "scope".
	ScopeClaim string `value:"${scope-claim:=scope}"`

	// RolesClaim is the claim carrying granted roles; its value may be a
	// space-delimited string or a JSON array. Default "roles".
	RolesClaim string `value:"${roles-claim:=roles}"`

	// Leeway is the clock-skew tolerance applied to exp/nbf/iat validation.
	Leeway time.Duration `value:"${leeway:=0}"`

	// TLS configures the certificate surface for the discovery/JWKS fetches:
	// a CA bundle (tls.ca-file) for a private issuer, the expected peer name
	// (tls.server-name) and an insecure escape hatch. Off by default.
	TLS security.TLSConfig `value:"${tls}"`
}

// Validate is the conf.Validator hook: exactly one verification key source
// must be set, and a pinned Algorithm must be compatible with it.
func (c Config) Validate() error {
	src, err := c.source()
	if err != nil {
		return err
	}
	_, err = validMethods(c, src)
	return err
}

// keySource identifies which verification material a Config selects.
type keySource int

const (
	sourceNone keySource = iota
	sourceHMAC
	sourcePEM
	sourceJWKS
	sourceIssuer
)

// source reports the single configured key source, or an error when zero or
// more than one is set.
func (c Config) source() (keySource, error) {
	var sources []keySource
	if c.Secret != "" {
		sources = append(sources, sourceHMAC)
	}
	if c.PublicKey != "" || c.PublicKeyFile != "" {
		sources = append(sources, sourcePEM)
	}
	if c.JWKSetURI != "" {
		sources = append(sources, sourceJWKS)
	}
	if c.IssuerURI != "" {
		sources = append(sources, sourceIssuer)
	}
	switch len(sources) {
	case 0:
		return sourceNone, errNoKeySource
	case 1:
		return sources[0], nil
	default:
		return sourceNone, errMultipleKeySources
	}
}

// issuer returns the expected "iss" claim: an explicit Issuer if set, else the
// IssuerURI (per OIDC, the issuer identifier equals the issuer URI), else "".
func (c Config) issuer() string {
	if c.Issuer != "" {
		return c.Issuer
	}
	return c.IssuerURI
}
