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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

var ctx = context.Background()

// mintHS signs claims with the given HMAC secret.
func mintHS(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(secret))
	assert.Error(t, err).Nil()
	return s
}

// mintAsym signs claims with the given RSA/ECDSA private key and kid header.
func mintAsym(t *testing.T, key any, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	if _, ok := key.(*ecdsa.PrivateKey); ok {
		tok = jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	}
	if kid != "" {
		tok.Header["kid"] = kid
	}
	s, err := tok.SignedString(key)
	assert.Error(t, err).Nil()
	return s
}

// pemPublic encodes an RSA/ECDSA public key as a PKIX PEM block.
func pemPublic(t *testing.T, pub any) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	assert.Error(t, err).Nil()
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func TestConfig_Source(t *testing.T) {
	_, err := (Config{}).source()
	assert.Error(t, err).Matches("no verification key source")

	_, err = Config{Secret: "s", JWKSetURI: "http://x"}.source()
	assert.Error(t, err).Matches("multiple verification key sources")

	_, err = Config{IssuerURI: "https://x", PublicKey: "pem"}.source()
	assert.Error(t, err).Matches("multiple verification key sources")

	src, err := Config{Secret: "s"}.source()
	assert.Error(t, err).Nil()
	assert.That(t, src).Equal(sourceHMAC)
}

func TestConfig_Issuer(t *testing.T) {
	// issuer-uri doubles as the expected iss; an explicit issuer wins.
	assert.String(t, Config{IssuerURI: "https://a"}.issuer()).Equal("https://a")
	assert.String(t, Config{IssuerURI: "https://a", Issuer: "https://b"}.issuer()).Equal("https://b")
	assert.String(t, Config{Secret: "s"}.issuer()).Equal("")
}

func TestValidMethods(t *testing.T) {
	// HMAC source without pin allows only HS*.
	m, err := validMethods(Config{}, sourceHMAC)
	assert.Error(t, err).Nil()
	assert.Slice(t, m).Equal([]string{"HS256", "HS384", "HS512"})

	// Pinning an HMAC alg on an asymmetric source is rejected — this is the
	// algorithm-confusion guard, and it holds for every remote key source too.
	for _, src := range []keySource{sourcePEM, sourceJWKS, sourceIssuer} {
		_, err = validMethods(Config{Algorithm: "HS256"}, src)
		assert.Error(t, err).Matches("not compatible with the configured key source")
	}

	// Pinning a compatible alg narrows to exactly that alg.
	m, err = validMethods(Config{Algorithm: "rs256"}, sourcePEM)
	assert.Error(t, err).Nil()
	assert.Slice(t, m).Equal([]string{"RS256"})
}

func TestValidate_HMAC(t *testing.T) {
	v, err := newValidator(Config{
		Secret:     "s3cret",
		Issuer:     "https://auth.example.com",
		Audiences:  []string{"api"},
		ScopeClaim: "scope",
		RolesClaim: "roles",
	})
	assert.Error(t, err).Nil()

	now := time.Now()
	token := mintHS(t, "s3cret", jwt.MapClaims{
		"sub": "alice", "iss": "https://auth.example.com", "aud": "api",
		"exp": now.Add(time.Hour).Unix(), "scope": "orders:read orders:write", "roles": []string{"admin"},
	})
	auth, err := v.Validate(ctx, token)
	assert.Error(t, err).Nil()
	assert.That(t, auth.Authenticated).True()
	assert.String(t, auth.Principal.Subject).Equal("alice")
	assert.That(t, auth.HasAllAuthorities("orders:read", "orders:write")).True()
	assert.That(t, auth.HasAuthority("admin")).True()
	assert.That(t, auth.HasAuthority("orders:delete")).False()

	cases := []struct {
		name   string
		mutate func(c jwt.MapClaims)
	}{
		{"wrong-secret", func(c jwt.MapClaims) {}}, // re-signed with another secret below
		{"expired", func(c jwt.MapClaims) { c["exp"] = now.Add(-time.Hour).Unix() }},
		{"missing-exp", func(c jwt.MapClaims) { delete(c, "exp") }},
		{"not-yet-valid", func(c jwt.MapClaims) { c["nbf"] = now.Add(time.Hour).Unix() }},
		{"issuer-mismatch", func(c jwt.MapClaims) { c["iss"] = "https://evil.example.com" }},
		{"audience-mismatch", func(c jwt.MapClaims) { c["aud"] = "other-api" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := jwt.MapClaims{
				"sub": "alice", "iss": "https://auth.example.com", "aud": "api",
				"exp": now.Add(time.Hour).Unix(),
			}
			tc.mutate(c)
			secret := "s3cret"
			if tc.name == "wrong-secret" {
				secret = "other"
			}
			_, err := v.Validate(ctx, mintHS(t, secret, c))
			assert.Error(t, err).NotNil()
		})
	}

	// exp within the leeway tolerance is accepted.
	vl, err := newValidator(Config{Secret: "s3cret", Leeway: 5 * time.Minute})
	assert.Error(t, err).Nil()
	_, err = vl.Validate(ctx, mintHS(t, "s3cret", jwt.MapClaims{"sub": "alice", "exp": now.Add(-time.Minute).Unix()}))
	assert.Error(t, err).Nil()
}

func TestValidate_StaticPublicKey(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	assert.Error(t, err).Nil()
	pemBytes := pemPublic(t, &rsaKey.PublicKey)
	now := time.Now()

	v, err := newValidator(Config{PublicKey: pemBytes})
	assert.Error(t, err).Nil()
	auth, err := v.Validate(ctx, mintAsym(t, rsaKey, "", jwt.MapClaims{"sub": "bob", "exp": now.Add(time.Hour).Unix()}))
	assert.Error(t, err).Nil()
	assert.String(t, auth.Principal.Subject).Equal("bob")

	// The same key from a file verifies too.
	file := filepath.Join(t.TempDir(), "pub.pem")
	assert.Error(t, os.WriteFile(file, []byte(pemBytes), 0o600)).Nil()
	vf, err := newValidator(Config{PublicKeyFile: file})
	assert.Error(t, err).Nil()
	_, err = vf.Validate(ctx, mintAsym(t, rsaKey, "", jwt.MapClaims{"sub": "bob", "exp": now.Add(time.Hour).Unix()}))
	assert.Error(t, err).Nil()

	// ES256 with an ECDSA PEM verifies, and pinning the algorithm still works.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	assert.Error(t, err).Nil()
	ve, err := newValidator(Config{PublicKey: pemPublic(t, &ecKey.PublicKey), Algorithm: "ES256"})
	assert.Error(t, err).Nil()
	_, err = ve.Validate(ctx, mintAsym(t, ecKey, "", jwt.MapClaims{"sub": "carol", "exp": now.Add(time.Hour).Unix()}))
	assert.Error(t, err).Nil()

	// Algorithm pinning rejects an otherwise-valid token signed differently.
	_, err = ve.Validate(ctx, mintAsym(t, rsaKey, "", jwt.MapClaims{"sub": "carol", "exp": now.Add(time.Hour).Unix()}))
	assert.Error(t, err).NotNil()
}

// TestAlgConfusion proves an attacker cannot sign with the RSA public key
// bytes as an HMAC secret against an asymmetric source.
func TestAlgConfusion(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	assert.Error(t, err).Nil()
	pemBytes := pemPublic(t, &rsaKey.PublicKey)
	v, err := newValidator(Config{PublicKey: pemBytes})
	assert.Error(t, err).Nil()
	forged := mintHS(t, pemBytes, jwt.MapClaims{"sub": "attacker", "exp": time.Now().Add(time.Hour).Unix()})
	_, err = v.Validate(ctx, forged)
	assert.Error(t, err).NotNil()

	err = (Config{PublicKey: pemBytes, Algorithm: "hs256"}).Validate()
	assert.Error(t, err).Matches("not compatible")
}

// fakeIdP stands in for an authorization server: it serves a discovery
// document and a JWKS at /jwks.json, and its key set can be rotated at will.
type fakeIdP struct {
	*httptest.Server
	t       *testing.T
	mu      chan struct{} // guards keys; a channel so handlers can share it
	keys    []jwk
	privs   map[string]*rsa.PrivateKey
	fetches atomic.Int32
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	idp := &fakeIdP{t: t, mu: make(chan struct{}, 1), privs: map[string]*rsa.PrivateKey{}}
	idp.mu <- struct{}{}
	idp.rotate("key-1")

	mux := http.NewServeMux()
	idp.Server = httptest.NewServer(mux)
	t.Cleanup(idp.Close)

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":   idp.URL,
			"jwks_uri": idp.URL + "/jwks.json",
		})
	})
	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		idp.fetches.Add(1)
		<-idp.mu
		defer func() { idp.mu <- struct{}{} }()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": idp.keys})
	})
	return idp
}

// rotate publishes a fresh RSA key under kid, replacing the published set.
func (idp *fakeIdP) rotate(kid string) *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	assert.Error(idp.t, err).Nil()
	<-idp.mu
	idp.privs[kid] = key
	idp.keys = []jwk{{
		Kty: "RSA", Kid: kid,
		N: base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
		E: base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
	}}
	idp.mu <- struct{}{}
	return key
}

// token mints an RS256 token signed by the key published under kid, carrying
// kid in its header.
func (idp *fakeIdP) token(kid string, claims jwt.MapClaims) string {
	return idp.tokenAs(kid, kid, claims)
}

// tokenAs mints an RS256 token signed by the key published under signKid but
// presenting headerKid in its header — how a token for an unknown kid looks.
func (idp *fakeIdP) tokenAs(signKid, headerKid string, claims jwt.MapClaims) string {
	idp.t.Helper()
	<-idp.mu
	key := idp.privs[signKid]
	idp.mu <- struct{}{}
	if key == nil {
		idp.t.Fatalf("fakeIdP has no key %q", signKid)
	}
	return mintAsym(idp.t, key, headerKid, claims)
}

// settle waits out the reload throttle, so the next validation is allowed to
// go back to the issuer.
func settle() {
	time.Sleep(minJWKSReload + 100*time.Millisecond)
}

func live() jwt.MapClaims {
	return jwt.MapClaims{"sub": "dave", "aud": "api", "exp": time.Now().Add(time.Hour).Unix()}
}

// TestRemoteKeys covers both remote key sources end to end: nothing is fetched
// at construction, the first validation loads the key set, the next one is
// served from the cache, and a foreign issuer is rejected for issuer-uri
// (which pins iss) but tolerated for jwk-set-uri (which does not).
func TestRemoteKeys(t *testing.T) {
	for name := range map[string]bool{"issuer-uri": true, "jwk-set-uri": true} {
		t.Run(name, func(t *testing.T) {
			idp := newFakeIdP(t)
			c := Config{Audiences: []string{"api"}}
			if name == "issuer-uri" {
				c.IssuerURI = idp.URL
			} else {
				c.JWKSetURI = idp.URL + "/jwks.json"
			}

			v, err := newValidator(c)
			assert.Error(t, err).Nil()
			assert.That(t, idp.fetches.Load()).Equal(int32(0)) // lazy: nothing fetched yet

			// issuer-uri pins the iss claim, so its tokens must carry it.
			signed := live()
			signed["iss"] = idp.URL
			auth, err := v.Validate(ctx, idp.token("key-1", signed))
			assert.Error(t, err).Nil()
			assert.String(t, auth.Principal.Subject).Equal("dave")
			assert.That(t, idp.fetches.Load()).Equal(int32(1))

			_, err = v.Validate(ctx, idp.token("key-1", signed))
			assert.Error(t, err).Nil()
			assert.That(t, idp.fetches.Load()).Equal(int32(1))

			foreign := live()
			foreign["iss"] = "https://evil.example.com"
			_, err = v.Validate(ctx, idp.token("key-1", foreign))
			if name == "issuer-uri" {
				assert.Error(t, err).NotNil()
			} else {
				assert.Error(t, err).Nil()
			}
		})
	}
}

// TestUnknownKidReloads proves a rotated key is picked up by the token that
// carries its new kid, without waiting for the refresh interval.
func TestUnknownKidReloads(t *testing.T) {
	idp := newFakeIdP(t)
	v, err := newValidator(Config{JWKSetURI: idp.URL + "/jwks.json", JWKSRefresh: time.Hour})
	assert.Error(t, err).Nil()

	_, err = v.Validate(ctx, idp.token("key-1", live()))
	assert.Error(t, err).Nil()

	// An unknown kid is throttled to one reload attempt per second: within the
	// window the token is rejected without going back to the issuer...
	_, err = v.Validate(ctx, idp.tokenAs("key-1", "ghost", live()))
	assert.Error(t, err).Matches("no JWKS key")
	assert.That(t, idp.fetches.Load()).Equal(int32(1))

	// ...and once the window has passed, a freshly rotated key is loaded.
	idp.rotate("key-2")
	settle()
	_, err = v.Validate(ctx, idp.token("key-2", live()))
	assert.Error(t, err).Nil()
	assert.That(t, idp.fetches.Load()).Equal(int32(2))

	// The old key is gone from the published set, so its tokens no longer verify.
	_, err = v.Validate(ctx, idp.token("key-1", live()))
	assert.Error(t, err).Matches("no JWKS key")
}

// TestStaleRefreshReloads proves the cache goes back to the issuer once the
// refresh interval elapses, even for a kid it already knows.
func TestStaleRefreshReloads(t *testing.T) {
	idp := newFakeIdP(t)
	v, err := newValidator(Config{JWKSetURI: idp.URL + "/jwks.json", JWKSRefresh: 50 * time.Millisecond})
	assert.Error(t, err).Nil()

	_, err = v.Validate(ctx, idp.token("key-1", live()))
	assert.Error(t, err).Nil()
	settle() // the interval has elapsed and the throttle window has passed
	_, err = v.Validate(ctx, idp.token("key-1", live()))
	assert.Error(t, err).Nil()
	assert.That(t, idp.fetches.Load()).Equal(int32(2))
}

// TestReloadFailureServesCachedKeys proves that once the issuer goes down the
// cache keeps answering with the keys it already has, and that it recovers
// when the issuer comes back with a rotated key.
func TestReloadFailureServesCachedKeys(t *testing.T) {
	idp := newFakeIdP(t)
	var down atomic.Bool
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		<-idp.mu
		defer func() { idp.mu <- struct{}{} }()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": idp.keys})
	})

	v, err := newValidator(Config{JWKSetURI: srv.URL + "/jwks.json", JWKSRefresh: 20 * time.Millisecond})
	assert.Error(t, err).Nil()
	_, err = v.Validate(ctx, idp.token("key-1", live()))
	assert.Error(t, err).Nil()

	down.Store(true)
	settle()
	_, err = v.Validate(ctx, idp.token("key-1", live()))
	assert.Error(t, err).Nil() // stale refresh failed, cached key served

	down.Store(false)
	idp.rotate("key-2")
	settle()
	_, err = v.Validate(ctx, idp.token("key-2", live()))
	assert.Error(t, err).Nil()
}

func TestDiscoveryFailure(t *testing.T) {
	// A discovery document that cannot be fetched fails construction (fail fast).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	_, err := newValidator(Config{IssuerURI: srv.URL})
	assert.Error(t, err).Matches("publishes no discovery document")

	// An issuer whose document names a different issuer is not trusted.
	idp := newFakeIdP(t)
	mux := http.NewServeMux()
	liar := httptest.NewServer(mux)
	t.Cleanup(liar.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": idp.URL, "jwks_uri": idp.URL + "/jwks.json"})
	})
	_, err = newValidator(Config{IssuerURI: liar.URL})
	assert.Error(t, err).Matches("advertises issuer")
}

// TestRFC8414Discovery proves an issuer that publishes only the OAuth2
// authorization-server metadata document (no OIDC) is still resolved.
func TestRFC8414Discovery(t *testing.T) {
	idp := newFakeIdP(t)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL, "jwks_uri": srv.URL + "/jwks.json"})
	})
	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		<-idp.mu
		defer func() { idp.mu <- struct{}{} }()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": idp.keys})
	})

	v, err := newValidator(Config{IssuerURI: srv.URL})
	assert.Error(t, err).Nil()
	claims := live()
	claims["iss"] = srv.URL
	_, err = v.Validate(ctx, idp.token("key-1", claims))
	assert.Error(t, err).Nil()
}

func TestConfigValidate(t *testing.T) {
	assert.Error(t, (Config{}).Validate()).Matches("no verification key source")
	assert.Error(t, (Config{Secret: "s", JWKSetURI: "http://x"}).Validate()).Matches("multiple verification key sources")
	assert.Error(t, (Config{Secret: "s", Algorithm: "RS256"}).Validate()).Matches("not compatible")
	assert.Error(t, (Config{PublicKey: "pem", Algorithm: "hs256"}).Validate()).Matches("not compatible")
	assert.Error(t, (Config{Secret: "s", Algorithm: "HS256"}).Validate()).Nil()
	assert.Error(t, (Config{JWKSetURI: "http://x"}).Validate()).Nil()
}

func TestNewValidatorErrors(t *testing.T) {
	_, err := newValidator(Config{PublicKey: "not a pem"})
	assert.Error(t, err).Matches("neither a valid RSA nor ECDSA PEM")
}

func TestClaimStrings(t *testing.T) {
	assert.Slice(t, claimStrings("a b c")).Equal([]string{"a", "b", "c"})
	assert.Slice(t, claimStrings([]any{"a", "b"})).Equal([]string{"a", "b"})
	assert.Slice(t, claimStrings([]string{"x"})).Equal([]string{"x"})
	assert.That(t, claimStrings(nil)).Nil()
}

// The Validator satisfies the framework-neutral seam.
var _ security.TokenValidator = (*Validator)(nil)
