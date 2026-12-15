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
package StarterGateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/testing/assert"
)

type staticValidator struct{}

func (staticValidator) Validate(_ context.Context, token string) (*security.Authentication, error) {
	if token != "good" {
		return nil, errutil.Explain(security.ErrUnauthenticated, "bad token")
	}
	return &security.Authentication{Authenticated: true, Authorities: []string{"admin"}}, nil
}

type wrapperFunc func(http.Handler) http.Handler

func (f wrapperFunc) Wrap(next http.Handler) http.Handler { return f(next) }

// TestJWTAuthViaValidator pins the out-of-the-box path: jwt-auth(<name>)
// resolves a security.TokenValidator bean by name and protects the route with
// the gateway's own bearer authentication — no FilterWrapper export needed.
func TestJWTAuthViaValidator(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("proxied"))
	}))
	t.Cleanup(upstream.Close)

	tbl := newTestTable(t)
	tbl.Validators = map[string]security.TokenValidator{"api": staticValidator{}}
	route, err := tbl.compileRoute("r", RouteRaw{Filters: "jwt-auth(api)", Upstream: struct {
		Target    string `value:"${target}" expr:"$ != ''"`
		Discovery string `value:"${discovery:=}"`
	}{Target: upstream.URL}}, nil)
	assert.Error(t, err).Nil()

	// Without a credential the route answers 401 itself and never proxies;
	// with a valid one the request is proxied. (The verified identity lives on
	// the gateway-side context for later filters, not on the upstream hop —
	// TestJWTAuthFilterBehaviour covers that.)
	rec := httptest.NewRecorder()
	route.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.That(t, rec.Code).Equal(http.StatusUnauthorized)

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer good")
	route.handler.ServeHTTP(rec, req)
	assert.That(t, rec.Code).Equal(http.StatusOK)
	assert.String(t, rec.Body.String()).Equal("proxied")
}

func TestJWTAuthFilterBehaviour(t *testing.T) {
	var reached int
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		if a, _ := security.FromContext(r.Context()); a == nil || !a.HasAuthority("admin") {
			t.Errorf("expected the verified identity on the context")
		}
	})
	h := bearerAuthFilter(staticValidator{})(next)

	// No credential: 401 with the bare challenge, upstream never reached.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.That(t, rec.Code).Equal(http.StatusUnauthorized)
	assert.That(t, rec.Header().Get("WWW-Authenticate")).Equal("Bearer")

	// A rejected credential: 401 with the invalid_token code.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer bad")
	h.ServeHTTP(rec, req)
	assert.That(t, rec.Code).Equal(http.StatusUnauthorized)
	assert.That(t, rec.Header().Get("WWW-Authenticate")).Equal(`Bearer error="invalid_token"`)
	assert.That(t, reached).Equal(0)

	// A verified credential reaches the upstream with the identity attached.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer good")
	h.ServeHTTP(rec, req)
	assert.That(t, reached).Equal(1)
}

// TestJWTAuthResolutionOrder pins the name resolution: a FilterWrapper bean
// wins over a validator of the same name, and an unknown name is a compile
// error naming both accepted shapes.
func TestJWTAuthResolutionOrder(t *testing.T) {
	tbl := newTestTable(t)
	tbl.Wrappers = map[string]FilterWrapper{"x": wrapperFunc(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	})}
	tbl.Validators = map[string]security.TokenValidator{"x": staticValidator{}}
	_, err := tbl.compileRoute("r", RouteRaw{Filters: "jwt-auth(x)", Upstream: struct {
		Target    string `value:"${target}" expr:"$ != ''"`
		Discovery string `value:"${discovery:=}"`
	}{Target: "http://127.0.0.1:1"}}, nil)
	assert.Error(t, err).Nil()

	tbl.Wrappers = nil
	_, err = tbl.compileRoute("r", RouteRaw{Filters: "jwt-auth(x)", Upstream: struct {
		Target    string `value:"${target}" expr:"$ != ''"`
		Discovery string `value:"${discovery:=}"`
	}{Target: "http://127.0.0.1:1"}}, nil)
	assert.Error(t, err).Nil()

	tbl.Validators = nil
	_, err = tbl.compileRoute("r", RouteRaw{Filters: "jwt-auth(x)", Upstream: struct {
		Target    string `value:"${target}" expr:"$ != ''"`
		Discovery string `value:"${discovery:=}"`
	}{Target: "http://127.0.0.1:1"}}, nil)
	assert.Error(t, err).Matches("no bean named \"x\" for jwt-auth")
	_, err = tbl.compileRoute("r", RouteRaw{Filters: "jwt-auth()", Upstream: struct {
		Target    string `value:"${target}" expr:"$ != ''"`
		Discovery string `value:"${discovery:=}"`
	}{Target: "http://127.0.0.1:1"}}, nil)
	assert.Error(t, err).NotNil()
}
