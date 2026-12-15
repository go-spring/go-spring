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
package StarterHTTPClient

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"golang.org/x/oauth2"
)

type countingTokenSource struct{ calls atomic.Int32 }

func (s *countingTokenSource) Token() (*oauth2.Token, error) {
	s.calls.Add(1)
	return &oauth2.Token{AccessToken: "route-token", TokenType: "Bearer"}, nil
}

// newRuntime yields an armed governance runtime for a direct-addressed
// route: a resilience manager over a local rate-limit factory and the
// outbound authorities, mirroring what the container assembles.
func newRuntime(t *testing.T) *governance.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	res, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	fact2, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	adm, err := admission.NewManager(fact2)
	assert.Error(t, err).Nil()
	return &governance.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		Directory:   discovery.NewManager(nil),
	}
}

// TestRouteOAuth2 proves an entry's ${oauth2} reference turns the route into
// an authenticated one: every request through it carries the token source's
// bearer token, the token is fetched once per call, and the resilience/
// trace layers beneath stay in place (the upstream still sees the request).
func TestRouteOAuth2(t *testing.T) {
	var seen string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(upstream.Close)

	rt := newRuntime(t)
	ts := &countingTokenSource{}
	r, err := newRoute(nil, "orders", Config{Addr: strings.TrimPrefix(upstream.URL, "http://"), OAuth2: "downstream"}, DefaultDriver{}, rt, rt.Traffic,
		map[string]oauth2.TokenSource{"downstream": ts})
	assert.Error(t, err).Nil()
	t.Cleanup(func() { _ = r.Close() })

	req, _ := http.NewRequest(http.MethodGet, "http://orders.local/x", nil)
	resp, err := r.rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.String(t, seen).Equal("Bearer route-token")
	assert.That(t, int(ts.calls.Load())).Equal(1)

	// A route without ${oauth2} sends nothing.
	plain, err := newRoute(nil, "plain", Config{Addr: strings.TrimPrefix(upstream.URL, "http://")}, DefaultDriver{}, rt, rt.Traffic, map[string]oauth2.TokenSource{"downstream": ts})
	assert.Error(t, err).Nil()
	t.Cleanup(func() { _ = plain.Close() })
	seen = "unset"
	req, _ = http.NewRequest(http.MethodGet, "http://plain.local/x", nil)
	resp, err = plain.rt.RoundTrip(req)
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	assert.String(t, seen).Equal("")
}

// TestRouteOAuth2UnknownSource proves a bad ${oauth2} reference fails at
// construction and names what is registered.
func TestRouteOAuth2UnknownSource(t *testing.T) {
	_, err := newRoute(nil, "orders", Config{Addr: "127.0.0.1:1", OAuth2: "nowhere"}, DefaultDriver{}, newRuntime(t), nil,
		map[string]oauth2.TokenSource{"downstream": &countingTokenSource{}})
	assert.Error(t, err).Matches(`cites oauth2 token source "nowhere"`)
	assert.Error(t, err).Matches(`\[downstream\]`)
}

// TestOAuth2TokenSourceCollectedByMap pins the collection shape: the route
// constructor takes every oauth2.TokenSource bean keyed by bean name.
func TestOAuth2TokenSourceCollectedByMap(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.orders.addr", "http://127.0.0.1:1")
		app.Property("spring.http-client.orders.oauth2", "downstream")
		app.Provide(func() oauth2.TokenSource { return &countingTokenSource{} }).Name("downstream")
	}).RunTest(t, func(ts *struct {
		Route *route `autowire:"orders"`
	}) {
		assert.That(t, ts.Route != nil).True()
	})
}
