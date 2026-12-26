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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// fakeIntrospector stands in for an authorization server's RFC 7662 endpoint.
// It records how it was called and answers from a fixed token table.
type fakeIntrospector struct {
	*httptest.Server
	calls     atomic.Int32
	lastBasic string
	lastForm  url.Values
	secret    string // the client secret it expects; "" accepts any
	status    atomic.Int32
}

var introspectionTable = map[string]map[string]any{
	"opaque-alice": {
		"active": true, "sub": "alice", "aud": "example-api",
		"scope": "orders:read orders:write", "roles": []any{"admin"}, "exp": 4102444800,
	},
	"opaque-bob":   {"active": true, "sub": "bob", "aud": "other-api", "scope": []any{"read"}},
	"opaque-multi": {"active": true, "sub": "carol", "aud": []any{"example-api", "x"}, "scope": "read"},
}

func newFakeIntrospector(t *testing.T, secret string) *fakeIntrospector {
	t.Helper()
	f := &fakeIntrospector{secret: secret}
	mux := http.NewServeMux()
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	mux.HandleFunc("/introspect", func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		_ = r.ParseForm()
		f.lastBasic = r.Header.Get("Authorization")
		f.lastForm = r.PostForm
		if st := int(f.status.Load()); st != 0 {
			w.WriteHeader(st)
			return
		}
		_, pass, hasBasic := r.BasicAuth()
		badSecret := hasBasic && pass != f.secret || !hasBasic && r.PostForm.Get("client_secret") != f.secret
		if f.secret != "" && badSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if intro, ok := introspectionTable[r.PostForm.Get("token")]; ok {
			_ = json.NewEncoder(w).Encode(intro)
			return
		}
		_, _ = w.Write([]byte(`{"active":false}`))
	})
	return f
}

func TestOpaqueValidator(t *testing.T) {
	as := newFakeIntrospector(t, "rs-secret")
	v, err := newOpaqueValidator(OpaqueConfig{IntrospectionURI: as.URL + "/introspect", ClientID: "rs", ClientSecret: "rs-secret", Audiences: []string{"example-api"}})
	assert.Error(t, err).Nil()

	ctx := context.Background()

	// A live token resolves to the identity the authorization server vouches
	// for: subject, audience, scopes and roles flattened into authorities.
	auth, err := v.Validate(ctx, "opaque-alice")
	assert.Error(t, err).Nil()
	assert.That(t, auth.Authenticated).True()
	assert.String(t, auth.Principal.Subject).Equal("alice")
	assert.That(t, auth.HasAllAuthorities("orders:read", "orders:write")).True()
	assert.That(t, auth.HasAuthority("admin")).True()

	// The token travels in the body; the client authenticates with Basic.
	assert.String(t, as.lastForm.Get("token")).Equal("opaque-alice")
	assert.String(t, as.lastForm.Get("token_type_hint")).Equal("access_token")
	assert.That(t, strings.HasPrefix(as.lastBasic, "Basic ")).True()

	// Array-valued scope and aud members are read like their string forms.
	auth, err = v.Validate(ctx, "opaque-multi")
	assert.Error(t, err).Nil()
	assert.That(t, auth.HasAuthority("read")).True()

	// A token for another audience, an inactive token and garbage are refused.
	_, err = v.Validate(ctx, "opaque-bob")
	assert.Error(t, err).NotNil()
	_, err = v.Validate(ctx, "revoked-or-unknown")
	assert.Error(t, err).Matches("not active")

	// No caching by default: every one of the four validations asked the endpoint.
	assert.That(t, int(as.calls.Load())).Equal(4)
}

func TestOpaqueValidator_AuthStyles(t *testing.T) {
	// post: credentials in the body.
	as := newFakeIntrospector(t, "rs-secret")
	v, err := newOpaqueValidator(OpaqueConfig{IntrospectionURI: as.URL + "/introspect", ClientID: "rs", ClientSecret: "rs-secret", ClientAuthMethod: "post"})
	assert.Error(t, err).Nil()
	_, err = v.Validate(context.Background(), "opaque-alice")
	assert.Error(t, err).Nil()
	assert.String(t, as.lastBasic).Equal("")
	assert.String(t, as.lastForm.Get("client_secret")).Equal("rs-secret")

	// none / no secret: client_id only, which the endpoint must accept on its own.
	as = newFakeIntrospector(t, "")
	v, err = newOpaqueValidator(OpaqueConfig{IntrospectionURI: as.URL + "/introspect", ClientID: "rs"})
	assert.Error(t, err).Nil()
	_, err = v.Validate(context.Background(), "opaque-alice")
	assert.Error(t, err).Nil()
	assert.String(t, as.lastForm.Get("client_id")).Equal("rs")
	assert.String(t, as.lastForm.Get("client_secret")).Equal("")

	// Wrong secret: the endpoint's 401 is an introspection failure, never an identity.
	as = newFakeIntrospector(t, "rs-secret")
	v, err = newOpaqueValidator(OpaqueConfig{IntrospectionURI: as.URL + "/introspect", ClientID: "rs", ClientSecret: "wrong"})
	assert.Error(t, err).Nil()
	_, err = v.Validate(context.Background(), "opaque-alice")
	assert.Error(t, err).Matches("introspection endpoint rejected client")
}

func TestOpaqueValidator_Cache(t *testing.T) {
	as := newFakeIntrospector(t, "")
	v, err := newOpaqueValidator(OpaqueConfig{IntrospectionURI: as.URL + "/introspect", ClientID: "rs", CacheTTL: 50 * time.Millisecond})
	assert.Error(t, err).Nil()

	// A positive answer is reused until the TTL elapses...
	for i := 0; i < 3; i++ {
		_, err = v.Validate(context.Background(), "opaque-alice")
		assert.Error(t, err).Nil()
	}
	assert.That(t, int(as.calls.Load())).Equal(1)

	// ...but each caller gets its own copy of the claims.
	a1, _ := v.Validate(context.Background(), "opaque-alice")
	a2, _ := v.Validate(context.Background(), "opaque-alice")
	assert.That(t, a1 == a2).False()

	// A negative answer is never cached: the endpoint is asked every time.
	for i := 0; i < 2; i++ {
		_, _ = v.Validate(context.Background(), "nope")
	}
	assert.That(t, int(as.calls.Load())).Equal(3)

	// Once the TTL passes the endpoint is asked again.
	time.Sleep(60 * time.Millisecond)
	_, err = v.Validate(context.Background(), "opaque-alice")
	assert.Error(t, err).Nil()
	assert.That(t, int(as.calls.Load())).Equal(4)
}

func TestOpaqueValidator_EndpointDown(t *testing.T) {
	as := newFakeIntrospector(t, "")
	v, err := newOpaqueValidator(OpaqueConfig{IntrospectionURI: as.URL + "/introspect", ClientID: "rs"})
	assert.Error(t, err).Nil()
	// The validator starts fine while the endpoint is failing — a resource
	// server's start must not hang on the authorization server's availability.
	as.status.Store(http.StatusBadGateway)
	_, err = v.Validate(context.Background(), "opaque-alice")
	assert.Error(t, err).Matches("status 502")
	as.Close()
	_, err = v.Validate(context.Background(), "opaque-alice")
	assert.Error(t, err).Matches("introspection endpoint unavailable")

	// The caller's context bounds the call.
	v, err = newOpaqueValidator(OpaqueConfig{IntrospectionURI: "http://127.0.0.1:1/introspect", ClientID: "rs", Timeout: 50 * time.Millisecond})
	assert.Error(t, err).Nil()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = v.Validate(ctx, "opaque-alice")
	assert.Error(t, err).NotNil()
}

// TestOpaqueWiring pins the bean shape: an opaque-token entry is a
// security.TokenValidator bean under its name, coexisting with JWT entries.
func TestOpaqueWiring(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.resourceserver.opaque-token.legacy.introspection-uri", "http://127.0.0.1:1/introspect")
		app.Property("spring.security.oauth2.resourceserver.opaque-token.legacy.client-id", "rs")
		app.Property("spring.security.oauth2.resourceserver.jwt.api.secret", "s3cret")
	}).RunTest(t, func(ts *struct {
		Opaque security.TokenValidator `autowire:"legacy"`
		JWT    security.TokenValidator `autowire:"api"`
	}) {
		_, isOpaque := ts.Opaque.(*OpaqueValidator)
		assert.That(t, isOpaque).True()
		_, isJWT := ts.JWT.(*Validator)
		assert.That(t, isJWT).True()
	})
}

// TestOpaqueConfigRequiredKeys pins the two required keys at binding time:
// introspection-uri and client-id must both be present and non-empty.
func TestOpaqueConfigRequiredKeys(t *testing.T) {
	const prefix = "${spring.security.oauth2.resourceserver.opaque-token.legacy}"

	var c OpaqueConfig
	err := conf.Bind(flatten.NewProperties(map[string]string{
		"spring.security.oauth2.resourceserver.opaque-token.legacy.client-id": "rs",
	}), &c, prefix)
	assert.Error(t, err).NotNil()

	err = conf.Bind(flatten.NewProperties(map[string]string{
		"spring.security.oauth2.resourceserver.opaque-token.legacy.introspection-uri": "http://127.0.0.1:1/introspect",
		"spring.security.oauth2.resourceserver.opaque-token.legacy.client-id":         "rs",
	}), &c, prefix)
	assert.Error(t, err).Nil()
	assert.String(t, c.IntrospectionURI).Equal("http://127.0.0.1:1/introspect")
	assert.String(t, c.ClientID).Equal("rs")
}
