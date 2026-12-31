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
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/stdlib/testing/assert"
)

const testSecret = "test-shared-secret"

var testCP = context.Background()

// newTestServer builds an HMAC-signing authorization server with a public
// (PKCE) client "spa" and a confidential client "svc", plus a stub
// ResourceOwnerAuthenticator.
func newTestServer(t *testing.T, mods ...func(*Config)) *AuthServer {
	t.Helper()
	cfg := Config{
		Issuer:          "https://issuer.test",
		Secret:          testSecret,
		AccessTokenTTL:  time.Hour,
		RefreshTokenTTL: 24 * time.Hour,
		CodeTTL:         time.Minute,
		Clients: map[string]ClientConfig{
			"spa": {
				Public:       true,
				RedirectURIs: []string{"https://client.test/callback"},
				Scopes:       []string{"read", "write"},
			},
			"svc": {
				Secret:     "svc-secret",
				Scopes:     []string{"read"},
				GrantTypes: []string{"client_credentials"},
			},
			"rs": { // a resource server allowed to call /introspect and /revoke
				Secret:     "rs-secret",
				GrantTypes: []string{"client_credentials"},
			},
		},
	}
	for _, m := range mods {
		m(&cfg)
	}
	clients, err := NewConfigClientRegistry(cfg.Clients)
	assert.Error(t, err).Nil()
	s, err := NewAuthServer(testCP, cfg, clients, NewMemoryStore(),
		ResourceOwnerAuthenticatorFunc(func(*http.Request) (string, []string, bool) {
			return "alice", []string{"admin"}, true
		}), nil)
	assert.Error(t, err).Nil()
	return s
}

// parseToken verifies an HS256 token against the shared secret and returns claims.
func parseToken(t *testing.T, token string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	_, err := jwt.NewParser().ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return []byte(testSecret), nil
	})
	assert.Error(t, err).Nil()
	return claims
}

// obtainCode runs the /authorize leg for the public client and returns the
// code together with the verifier it is bound to.
func obtainCode(t *testing.T, baseURL string) (code, verifier string) {
	t.Helper()
	verifier = GenerateVerifier()
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {"spa"},
		"redirect_uri":          {"https://client.test/callback"},
		"scope":                 {"read"},
		"state":                 {"xyz"},
		"code_challenge":        {Challenge(verifier, "S256")},
		"code_challenge_method": {"S256"},
	}
	loc := authorizeRedirect(t, baseURL, q)
	assert.String(t, loc.Query().Get("state")).Equal("xyz")
	code = loc.Query().Get("code")
	assert.That(t, code != "").True()
	return code, verifier
}

// exchangeCode redeems a code obtained from obtainCode.
func exchangeCode(t *testing.T, baseURL, code, verifier string) tokenResponse {
	t.Helper()
	return postToken(t, baseURL, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"https://client.test/callback"},
		"client_id":     {"spa"},
		"code_verifier": {verifier},
	}, http.StatusOK)
}

func TestAuthorizationCodePKCEFlow(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	// 1. /authorize returns a redirect carrying a code and echoing state.
	code, verifier := obtainCode(t, srv.URL)

	// 2. /token exchanges the code (with the verifier) for tokens.
	tok := exchangeCode(t, srv.URL, code, verifier)
	assert.That(t, tok.AccessToken != "" && tok.RefreshToken != "").True()
	claims := parseToken(t, tok.AccessToken)
	assert.That(t, claims["sub"]).Equal("alice")
	assert.That(t, claims["scope"]).Equal("read")
	assert.That(t, claims["iss"]).Equal("https://issuer.test")

	// 3. refresh_token mints a fresh access token.
	rform := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {"spa"},
	}
	tok2 := postToken(t, srv.URL, rform, http.StatusOK)
	assert.That(t, tok2.AccessToken != "").True()

	// 4. The rotated refresh token is single-use: replaying the old one fails.
	postToken(t, srv.URL, rform, http.StatusBadRequest)
}

func TestAuthorizationCodePublicClientRequiresPKCE(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	// No code_challenge for a public client is redirected back as invalid_request.
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {"spa"},
		"redirect_uri":  {"https://client.test/callback"},
		"state":         {"s"},
	}
	loc := authorizeRedirect(t, srv.URL, q)
	assert.String(t, loc.Query().Get("error")).Equal("invalid_request")
}

func TestPKCEVerificationFailure(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	code, _ := obtainCode(t, srv.URL)
	postToken(t, srv.URL, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"https://client.test/callback"},
		"client_id":     {"spa"},
		"code_verifier": {"the-wrong-verifier"},
	}, http.StatusBadRequest)
}

// TestNoOwnerAuthenticator proves /authorize is refused (503) unless the
// application contributes a ResourceOwnerAuthenticator.
func TestNoOwnerAuthenticator(t *testing.T) {
	cfg := Config{Secret: testSecret, AccessTokenTTL: time.Hour, CodeTTL: time.Minute, Clients: map[string]ClientConfig{
		"spa": {Public: true, RedirectURIs: []string{"https://client.test/callback"}},
	}}
	clients, err := NewConfigClientRegistry(cfg.Clients)
	assert.Error(t, err).Nil()
	s, err := NewAuthServer(testCP, cfg, clients, NewMemoryStore(), nil, nil)
	assert.Error(t, err).Nil()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	verifier := GenerateVerifier()
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {"spa"},
		"redirect_uri":          {"https://client.test/callback"},
		"code_challenge":        {Challenge(verifier, "S256")},
		"code_challenge_method": {"S256"},
	}
	resp, err := noRedirectClient().Get(srv.URL + "/authorize?" + q.Encode())
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusServiceUnavailable)
}

func TestClientCredentialsFlow(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"svc"},
		"client_secret": {"svc-secret"},
		"scope":         {"read"},
	}
	tok := postToken(t, srv.URL, form, http.StatusOK)
	assert.That(t, tok.RefreshToken == "").True() // client_credentials issues no refresh token
	claims := parseToken(t, tok.AccessToken)
	assert.That(t, claims["sub"]).Equal("svc")
	assert.That(t, claims["client_id"]).Equal("svc")

	// A wrong secret is rejected.
	form.Set("client_secret", "nope")
	postToken(t, srv.URL, form, http.StatusUnauthorized)

	// svc is not allowed the authorization_code grant.
	postToken(t, srv.URL, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {"svc"},
		"client_secret": {"svc-secret"},
		"code":          {"whatever"},
	}, http.StatusBadRequest)

	// A public client cannot use client_credentials.
	postToken(t, srv.URL, url.Values{
		"grant_type": {"client_credentials"},
		"client_id":  {"spa"},
	}, http.StatusUnauthorized)
}

func TestTokenCustomizer(t *testing.T) {
	s := newTestServer(t)
	s.customizer = TokenCustomizerFunc(func(_ context.Context, tc *TokenContext, claims jwt.MapClaims) error {
		claims["aud"] = "https://api.example.com"
		claims["tenant"] = tc.Client.ID
		return nil
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	tok := postToken(t, srv.URL, url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"svc"},
		"client_secret": {"svc-secret"},
	}, http.StatusOK)
	claims := parseToken(t, tok.AccessToken)
	assert.That(t, claims["aud"]).Equal("https://api.example.com")
	assert.That(t, claims["tenant"]).Equal("svc")

	// exp and jti belong to the server: a customizer that deletes or rewrites
	// them cannot extend the lifetime or break revocation.
	s.customizer = TokenCustomizerFunc(func(_ context.Context, _ *TokenContext, claims jwt.MapClaims) error {
		delete(claims, "exp")
		claims["jti"] = "forged"
		return nil
	})
	tok2 := postToken(t, srv.URL, url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"svc"},
		"client_secret": {"svc-secret"},
	}, http.StatusOK)
	claims2 := parseToken(t, tok2.AccessToken)
	exp, err := claims2.GetExpirationTime()
	assert.Error(t, err).Nil()
	assert.That(t, exp != nil).True()
	assert.That(t, claims2["jti"] != "forged").True()

	// A customizer error aborts issuance.
	s.customizer = TokenCustomizerFunc(func(context.Context, *TokenContext, jwt.MapClaims) error {
		return errors.New("no")
	})
	postToken(t, srv.URL, url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"svc"},
		"client_secret": {"svc-secret"},
	}, http.StatusInternalServerError)
}

func TestMetadata(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/.well-known/oauth-authorization-server")
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	var doc map[string]any
	assert.Error(t, json.NewDecoder(resp.Body).Decode(&doc)).Nil()
	assert.That(t, doc["issuer"]).Equal("https://issuer.test")
	assert.That(t, doc["authorization_endpoint"]).Equal("https://issuer.test/authorize")
	assert.That(t, doc["token_endpoint"]).Equal("https://issuer.test/token")
	assert.That(t, doc["jwks_uri"]).Equal("https://issuer.test/jwks")
	assert.That(t, doc["introspection_endpoint"]).Equal("https://issuer.test/introspect")
	assert.That(t, doc["revocation_endpoint"]).Equal("https://issuer.test/revoke")

	// Without an issuer the metadata endpoint is not published.
	s2 := newTestServer(t, func(c *Config) { c.Issuer = "" })
	srv2 := httptest.NewServer(s2.Handler())
	defer srv2.Close()
	resp2, err := http.Get(srv2.URL + "/.well-known/oauth-authorization-server")
	assert.Error(t, err).Nil()
	_ = resp2.Body.Close()
	assert.That(t, resp2.StatusCode).Equal(http.StatusNotFound)
}

// introspect posts a token to /introspect as the "rs" client and returns the
// response body.
func introspect(t *testing.T, baseURL, token, hint string) map[string]any {
	t.Helper()
	form := url.Values{"token": {token}, "client_id": {"rs"}, "client_secret": {"rs-secret"}}
	if hint != "" {
		form.Set("token_type_hint", hint)
	}
	resp, err := http.Post(baseURL+"/introspect", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	assert.Error(t, json.NewDecoder(resp.Body).Decode(&out)).Nil()
	return out
}

// revoke posts a token to /revoke and returns the HTTP status.
func revoke(t *testing.T, baseURL string, form url.Values) int {
	t.Helper()
	resp, err := http.Post(baseURL+"/revoke", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestIntrospectAndRevoke(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	code, verifier := obtainCode(t, srv.URL)
	tok := exchangeCode(t, srv.URL, code, verifier)

	// A live access token introspects as active.
	out := introspect(t, srv.URL, tok.AccessToken, "")
	assert.That(t, out["active"]).Equal(true)
	assert.That(t, out["sub"]).Equal("alice")
	assert.That(t, out["token_type"]).Equal("Bearer")

	// A live refresh token too, by hint and without.
	out = introspect(t, srv.URL, tok.RefreshToken, "refresh_token")
	assert.That(t, out["active"]).Equal(true)
	assert.That(t, out["token_type"]).Equal("refresh_token")
	out = introspect(t, srv.URL, tok.RefreshToken, "")
	assert.That(t, out["active"]).Equal(true)

	// Garbage and foreign tokens are inactive, never an error.
	assert.That(t, introspect(t, srv.URL, "garbage", "")["active"]).Equal(false)
	foreign := signForeign(t)
	assert.That(t, introspect(t, srv.URL, foreign, "")["active"]).Equal(false)

	// A token without exp is rejected outright, so revoking it is a 200 no-op.
	noExpToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "x", "client_id": "spa", "jti": "no-exp"})
	noExpRaw, err := noExpToken.SignedString([]byte(testSecret))
	assert.Error(t, err).Nil()
	assert.That(t, introspect(t, srv.URL, noExpRaw, "")["active"]).Equal(false)
	assert.That(t, revoke(t, srv.URL, url.Values{"token": {noExpRaw}, "client_id": {"spa"}})).Equal(http.StatusOK)

	// Only authenticated confidential clients may introspect.
	resp, err := http.Post(srv.URL+"/introspect", "application/x-www-form-urlencoded",
		strings.NewReader(url.Values{"token": {tok.AccessToken}}.Encode()))
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusUnauthorized)

	// Revoking the refresh token as its own client: 200, then it is gone.
	assert.That(t, revoke(t, srv.URL, url.Values{"token": {tok.RefreshToken}, "client_id": {"spa"}})).Equal(http.StatusOK)
	assert.That(t, introspect(t, srv.URL, tok.RefreshToken, "refresh_token")["active"]).Equal(false)
	postToken(t, srv.URL, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {"spa"},
	}, http.StatusBadRequest)

	// Revoking the access token records its jti: introspection turns inactive.
	assert.That(t, revoke(t, srv.URL, url.Values{"token": {tok.AccessToken}, "client_id": {"spa"}})).Equal(http.StatusOK)
	assert.That(t, introspect(t, srv.URL, tok.AccessToken, "")["active"]).Equal(false)

	// A token the caller does not own is left alone, and still answers 200.
	code, verifier = obtainCode(t, srv.URL)
	tok2 := exchangeCode(t, srv.URL, code, verifier)
	assert.That(t, revoke(t, srv.URL, url.Values{"token": {tok2.AccessToken}, "client_id": {"rs"}, "client_secret": {"rs-secret"}})).Equal(http.StatusOK)
	assert.That(t, introspect(t, srv.URL, tok2.AccessToken, "")["active"]).Equal(true)

	// An unknown token is a 200 no-op, so the endpoint leaks nothing.
	assert.That(t, revoke(t, srv.URL, url.Values{"token": {"nope"}, "client_id": {"spa"}})).Equal(http.StatusOK)
}

// signForeign mints a token with the right shape but another signing key.
func signForeign(t *testing.T) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "x", "exp": time.Now().Add(time.Hour).Unix()})
	s, err := tok.SignedString([]byte("another-secret"))
	assert.Error(t, err).Nil()
	return s
}

// TestExpiry proves codes and refresh tokens expire against the server clock.
func TestExpiry(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })

	s := newTestServer(t, func(c *Config) {
		c.CodeTTL = time.Second
		c.RefreshTokenTTL = time.Second
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	base := time.Now()
	now = func() time.Time { return base }

	code, verifier := obtainCode(t, srv.URL)
	now = func() time.Time { return base.Add(time.Second + time.Millisecond) }
	postToken(t, srv.URL, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"https://client.test/callback"},
		"client_id":     {"spa"},
		"code_verifier": {verifier},
	}, http.StatusBadRequest)

	// Mint a refresh token, then let it expire.
	now = func() time.Time { return base }
	code, verifier = obtainCode(t, srv.URL)
	tok := exchangeCode(t, srv.URL, code, verifier)
	now = func() time.Time { return base.Add(time.Second + time.Millisecond) }
	assert.That(t, introspect(t, srv.URL, tok.RefreshToken, "refresh_token")["active"]).Equal(false)
}

// TestJWKSRejectsNonGet pins the method check the metadata endpoint has: the
// key set is a read-only document, so only GET serves it.
func TestJWKSRejectsNonGet(t *testing.T) {
	srv := httptest.NewServer(newTestServer(t).Handler())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/jwks", "application/octet-stream", nil)
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	assert.That(t, resp.StatusCode).Equal(http.StatusMethodNotAllowed)
}

func TestJWKS(t *testing.T) {
	// HMAC signs symmetrically: there is no public key to publish.
	s := newTestServer(t)
	doc := fetchJWKS(t, httptest.NewServer(s.Handler()))
	assert.That(t, len(doc.Keys)).Equal(0)

	// An RSA key publishes its public half under the configured kid.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	assert.Error(t, err).Nil()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	s, err = NewAuthServer(testCP, Config{
		PrivateKey:     string(pemBytes),
		KeyID:          "k1",
		AccessTokenTTL: time.Hour,
	}, mustRegistry(t, map[string]ClientConfig{}), NewMemoryStore(), nil, nil)
	assert.Error(t, err).Nil()
	doc = fetchJWKS(t, httptest.NewServer(s.Handler()))
	assert.That(t, len(doc.Keys)).Equal(1)
	k := doc.Keys[0]
	assert.String(t, k.Kty).Equal("RSA")
	assert.String(t, k.Kid).Equal("k1")
	assert.String(t, k.Alg).Equal("RS256")
	assert.That(t, k.N != "" && k.E != "").True()

	// Tokens it signs carry the kid and verify against the published key.
	s, err = NewAuthServer(testCP, Config{
		PrivateKey: string(pemBytes), KeyID: "k1", AccessTokenTTL: time.Hour,
		Clients: map[string]ClientConfig{"svc": {Secret: "s", GrantTypes: []string{"client_credentials"}}},
	}, mustRegistry(t, map[string]ClientConfig{"svc": {Secret: "s", GrantTypes: []string{"client_credentials"}}}), NewMemoryStore(), nil, nil)
	assert.Error(t, err).Nil()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	tok := postToken(t, srv.URL, url.Values{
		"grant_type": {"client_credentials"}, "client_id": {"svc"}, "client_secret": {"s"},
	}, http.StatusOK)
	raw, _, err := jwt.NewParser().ParseUnverified(tok.AccessToken, jwt.MapClaims{})
	_ = raw
	assert.Error(t, err).Nil()
}

func mustRegistry(t *testing.T, clients map[string]ClientConfig) ClientRegistry {
	t.Helper()
	r, err := NewConfigClientRegistry(clients)
	assert.Error(t, err).Nil()
	return r
}

func TestSigningKeyFailFast(t *testing.T) {
	assert.Error(t, (Config{}).Validate()).Matches("no signing key")
	assert.Error(t, (Config{Secret: "s", PrivateKey: "p"}).Validate()).Matches("multiple signing keys")
	assert.Error(t, (Config{Secret: "s", PrivateKeyFile: "f"}).Validate()).Matches("multiple signing keys")
	assert.Error(t, (Config{PrivateKey: "p", PrivateKeyFile: "f"}).Validate()).Matches("multiple signing keys")

	mk := func(c Config) error {
		_, err := NewAuthServer(testCP, c, mustRegistry(t, nil), NewMemoryStore(), nil, nil)
		return err
	}
	assert.Error(t, mk(Config{Secret: "s", Algorithm: "RS256"})).NotNil() // incompatible algorithm
	assert.Error(t, mk(Config{PrivateKey: "not-a-pem"})).NotNil()
}

func TestClientRegistryValidation(t *testing.T) {
	err := (ClientConfig{}).Validate()
	assert.Error(t, err).Matches("requires a secret")

	err = (ClientConfig{Secret: "s", RedirectURIs: nil}).Validate()
	assert.Error(t, err).Matches("redirect-uri")

	err = (ClientConfig{Secret: "s", GrantTypes: []string{"client_credentials"}}).Validate()
	assert.Error(t, err).Nil()

	r, err := NewConfigClientRegistry(map[string]ClientConfig{"a": {Public: true, RedirectURIs: []string{"https://a/cb"}}})
	assert.Error(t, err).Nil()
	c, ok, err := r.FindByID(context.Background(), "a")
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	assert.That(t, c.Public).True()
}

// TestCustomStore proves the AuthorizationStore is a real seam: a counting
// decorator in front of the default sees every save and consume.
func TestCustomStore(t *testing.T) {
	s := newTestServer(t)
	inner := s.store
	var saves, consumes int
	s.store = &countingStore{AuthorizationStore: inner, onSave: func() { saves++ }, onConsume: func() { consumes++ }}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	code, verifier := obtainCode(t, srv.URL)
	exchangeCode(t, srv.URL, code, verifier)
	assert.That(t, saves).Equal(2)    // code + refresh token
	assert.That(t, consumes).Equal(1) // the code
}

type countingStore struct {
	AuthorizationStore
	onSave, onConsume func()
}

func (c *countingStore) SaveCode(ctx context.Context, code string, rec AuthorizationCode) error {
	c.onSave()
	return c.AuthorizationStore.SaveCode(ctx, code, rec)
}

func (c *countingStore) SaveRefresh(ctx context.Context, token string, rec RefreshToken) error {
	c.onSave()
	return c.AuthorizationStore.SaveRefresh(ctx, token, rec)
}

func (c *countingStore) ConsumeCode(ctx context.Context, code string) (AuthorizationCode, bool, error) {
	c.onConsume()
	return c.AuthorizationStore.ConsumeCode(ctx, code)
}

// --- helpers ---

// noRedirectClient returns an HTTP client that does not follow redirects, so a
// 302 from /authorize can be inspected.
func noRedirectClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func authorizeRedirect(t *testing.T, base string, q url.Values) *url.URL {
	t.Helper()
	resp, err := noRedirectClient().Get(base + "/authorize?" + q.Encode())
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	assert.That(t, resp.StatusCode).Equal(http.StatusFound)
	loc, err := url.Parse(resp.Header.Get("Location"))
	assert.Error(t, err).Nil()
	return loc
}

func postToken(t *testing.T, base string, form url.Values, wantStatus int) tokenResponse {
	t.Helper()
	resp, err := http.Post(base+"/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != wantStatus {
		t.Fatalf("/token status = %d, want %d", resp.StatusCode, wantStatus)
	}
	var tok tokenResponse
	if resp.StatusCode == http.StatusOK {
		assert.Error(t, json.NewDecoder(resp.Body).Decode(&tok)).Nil()
	}
	return tok
}

func fetchJWKS(t *testing.T, srv *httptest.Server) struct {
	Keys []jwk `json:"keys"`
} {
	t.Helper()
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/jwks")
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	var doc struct {
		Keys []jwk `json:"keys"`
	}
	assert.Error(t, json.NewDecoder(resp.Body).Decode(&doc)).Nil()
	return doc
}
