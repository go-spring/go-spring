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
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Direct (non-gs) construction must now supply the governance authorities: they
// are REQUIRED because the packages that own them register them, so the
// container always provides them. A test that calls the constructor directly
// passes the same unarmed ones the container would.
var (
	testMgr = func() *resilience.Manager {
		fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
		if err != nil {
			panic(err)
		}
		m, err := resilience.NewManager(fact)
		if err != nil {
			panic(err)
		}
		return m
	}()
	testInj   = clientfault.NewManager()
	testLbMgr = newLbManager()
)

// fixedDiscovery serves a fixed endpoint set.
type fixedDiscovery struct{ eps []discovery.Endpoint }

func (s fixedDiscovery) Resolve(context.Context, string) ([]discovery.Endpoint, error) {
	return s.eps, nil
}

// recordRT records the host of every request it sees and returns a canned status.
type recordRT struct {
	mu     sync.Mutex
	hosts  []string
	status int
}

func (r *recordRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.hosts = append(r.hosts, req.URL.Host)
	r.mu.Unlock()
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Body: http.NoBody, Header: http.Header{}}, nil
}

func TestNewTransport_DirectMode(t *testing.T) {
	rec := &recordRT{}
	rt, err := NewTransport(context.Background(), TransportConfig{Base: rec}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:8080/ping", nil)
	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	// Direct mode leaves the host untouched.
	assert.That(t, rec.hosts).Equal([]string{"127.0.0.1:8080"})
}

func TestNewTransport_AddrPinsHost(t *testing.T) {
	rec := &recordRT{}
	rt, err := NewTransport(context.Background(), TransportConfig{Addr: "10.9.8.7:80", Base: rec}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	// Even when the generated client sets a different (or empty) Target, direct
	// Addr mode pins every request to the configured address.
	req, _ := http.NewRequest(http.MethodGet, "http://ignored-target/ping", nil)
	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, rec.hosts).Equal([]string{"10.9.8.7:80"})
}

// Family-wide precedence (discovery.Addressing): with Addr AND ServiceName both
// set, service-name routes and Addr is unused — outside mesh mode the request
// lands on a discovered endpoint, never on the configured Addr. (Own label: the
// suite's shared LB manager takes one chain per service.)
func TestNewTransport_ServiceNameWinsOverAddr(t *testing.T) {
	rec := &recordRT{}
	rt, err := NewTransport(context.Background(), TransportConfig{
		ServiceName: "both-set",
		Addr:        "10.9.8.7:80",
		Discovery:   fixedDiscovery{eps: []discovery.Endpoint{{Addr: "10.0.0.1:9000", Healthy: true}}},
		Base:        rec,
	}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	req, _ := http.NewRequest(http.MethodGet, "http://both-set/ping", nil)
	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, rec.hosts).Equal([]string{"10.0.0.1:9000"})
}

func TestNewTransport_DiscoveryRewritesHost(t *testing.T) {
	backend := fixedDiscovery{eps: []discovery.Endpoint{
		{Addr: "10.0.0.1:9000", Healthy: true},
		{Addr: "10.0.0.2:9000", Healthy: true},
	}}

	rec := &recordRT{}
	rt, err := NewTransport(context.Background(), TransportConfig{
		ServiceName: "user-svc",
		Discovery:   backend,
		Base:        rec,
	}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	for range 4 {
		req, _ := http.NewRequest(http.MethodGet, "http://user-svc/ping", nil)
		_, err = rt.RoundTrip(req)
		assert.That(t, err).Nil()
	}
	// Round-robin over the two discovered endpoints, never the service name.
	// The cycle's starting phase is random by design (a fleet of clients that
	// starts together must not send its first picks to one instance), so pin
	// the ALTERNATION and the coverage, not the absolute first pick.
	assert.That(t, len(rec.hosts)).Equal(4)
	seen := map[string]bool{}
	for i, h := range rec.hosts {
		assert.That(t, h == "10.0.0.1:9000" || h == "10.0.0.2:9000").True()
		seen[h] = true
		if i > 0 {
			assert.That(t, h != rec.hosts[i-1]).True() // strict alternation
		}
	}
	assert.That(t, len(seen)).Equal(2)
}

func TestNewTransport_FailFast(t *testing.T) {
	// A discovery backend whose seed Resolve fails -> fail fast.
	_, err := NewTransport(context.Background(), TransportConfig{ServiceName: "x", Discovery: errorDiscovery{}}, testCenter(testMgr, testInj, testLbMgr))
	assert.Error(t, err).Matches("resolve")
}

// TestGovernSelection_RebuildsThroughTheChain pins the transport's governance
// wiring: a discovery-routed transport builds a chain registered under the
// service's label, so a rule that moves the selection REBUILDS that chain, and
// the live transport keeps serving across the rebuild. (The mapping from a
// governance rule to a Selection, and the strategy-swap behaviour itself, are
// loadbalance's concern, covered by that package's tests.)
func TestGovernSelection_RebuildsThroughTheChain(t *testing.T) {
	mgr := newLbManager()
	rec := &recordRT{}
	rt, err := NewTransport(context.Background(), TransportConfig{
		ServiceName: "orders",
		Discovery:   fixedDiscovery{eps: []discovery.Endpoint{{Addr: "10.0.0.1:9000", Healthy: true}}},
		Base:        rec,
	}, testCenter(testMgr, testInj, mgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	// The base chain routes to the discovered endpoint.
	req, _ := http.NewRequest(http.MethodGet, "http://orders/ping", nil)
	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, rec.hosts[0]).Equal("10.0.0.1:9000")

	// A rule for this service's label rebuilds the chain underneath the live
	// transport; the next request is served by the new generation.
	mgr.Apply(context.Background(), loadbalance.Settings{Selection: loadbalance.Selection{
		Balancer:               balancer.ConsistentHash,
		ConsistentHashReplicas: 100,
		RequestFailures:        3,
	}})

	req2, _ := http.NewRequest(http.MethodGet, "http://orders/ping", nil)
	_, err = rt.RoundTrip(req2)
	assert.That(t, err).Nil()
	assert.Number(t, len(rec.hosts)).Equal(2)
	assert.That(t, rec.hosts[1]).Equal("10.0.0.1:9000")
}

// errorDiscovery always fails Resolve, to exercise the seed fail-fast.
type errorDiscovery struct{}

func (errorDiscovery) Resolve(context.Context, string) ([]discovery.Endpoint, error) {
	return nil, errors.New("resolve boom")
}

func TestNewTransport_ResilienceBreakerFastFails(t *testing.T) {
	rec := &recordRT{status: http.StatusInternalServerError}

	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.That(t, err).Nil()
	mgr, err := resilience.NewManager(fact)
	assert.That(t, err).Nil()
	assert.Error(t, mgr.ApplyBreaker(resilience.BreakerSettings{Services: []resilience.BreakerService{{
		Service: "http",
		Rules: []resilience.BreakerRule{{
			ActionMatch:   matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			BreakerPolicy: resilience.BreakerPolicy{ErrorThreshold: 2},
		}},
	}}})).Nil()
	t.Cleanup(func() { _ = mgr.Close() })

	rt, err := NewTransport(context.Background(), TransportConfig{
		Executor: mgr.Wrap("svc", nil, resilience.TimeoutRetry{}),
		Base:     rec,
	}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	// Drive consecutive 5xx failures to trip the breaker.
	for range 2 {
		req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
		_, _ = rt.RoundTrip(req)
	}
	before := len(rec.hosts)

	// Once open, the breaker rejects before reaching the base transport.
	req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
	_, err = rt.RoundTrip(req)
	assert.Error(t, err).Matches("circuit")
	assert.That(t, len(rec.hosts)).Equal(before) // base was not hit again
}

// headerRT records whether a given header was present on the request it saw.
type headerRT struct {
	seen      bool
	headerKey string
}

func (h *headerRT) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get(h.headerKey) != "" {
		h.seen = true
	}
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
}

func TestNewTransport_InjectsLoadTestMarker(t *testing.T) {
	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	rec := &headerRT{headerKey: "X-Traffic"}
	rt, err := NewTransport(context.Background(), TransportConfig{Base: rec}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	// Plain ctx: no marker header on the wire.
	req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
	_, _ = rt.RoundTrip(req)
	assert.That(t, rec.seen).False()

	// Load-test ctx: the traffic layer injects the marker header.
	req2, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
	req2 = req2.WithContext(prop.WithKind(context.Background(), traffic.KindLoadTest))
	_, _ = rt.RoundTrip(req2)
	assert.That(t, rec.seen).True()
}

func TestNewTransport_WrapTransportIsOutermost(t *testing.T) {
	// WrapTransport sits OUTSIDE the traffic layer (the outermost seam), so it
	// sees the request before traffic injects the load-test header — but it can
	// still detect load-test traffic directly via ctx, and the inner base still
	// receives the injected header. This proves the user seam wraps the whole
	// built-in stack and can both observe (via ctx) and delegate.
	var wrapperRan, wrapperSawHeaderBeforeTraffic, wrapperSawLoadTestCtx bool
	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	base := &headerRT{headerKey: "X-Traffic"}
	rt, err := NewTransport(context.Background(), TransportConfig{
		Base: base,
		WrapTransport: func(inner http.RoundTripper) http.RoundTripper {
			return roundTripFunc(func(req *http.Request) (*http.Response, error) {
				wrapperRan = true
				// Outermost: header not yet injected by the traffic layer below.
				wrapperSawHeaderBeforeTraffic = req.Header.Get("X-Traffic") != ""
				// ...but the ctx is already tagged, so a wrapper can always tell.
				wrapperSawLoadTestCtx = traffic.IsLoadTest(req.Context(), prop)
				return inner.RoundTrip(req)
			})
		},
	}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
	req = req.WithContext(prop.WithKind(context.Background(), traffic.KindLoadTest))
	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, wrapperRan).True()
	assert.That(t, wrapperSawHeaderBeforeTraffic).False() // traffic runs below the wrapper
	assert.That(t, wrapperSawLoadTestCtx).True()          // ctx is readable at any layer
	assert.That(t, base.seen).True()                      // inner base got the injected header
}

// roundTripFunc adapts a function into an http.RoundTripper for tests.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestNewTransport_WrapExecReplacesDefault(t *testing.T) {
	rec := &recordRT{}
	called := false
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewTransport(context.Background(), TransportConfig{
		Base:     rec,
		Executor: mgr.Wrap("test-service", nil, resilience.TimeoutRetry{}),
		WrapExec: func(e chain.Executor) chain.Executor {
			called = true
			return e
		},
	}, testCenter(testMgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	resp, err := rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.That(t, called).True()
}

// TestNewTransport_ResilienceFollowsManager proves the default executor comes
// from the injected manager — the same [resilience.Manager.Wrap] path
// every other client starter takes — so arming that manager hot-swaps the policy
// behind a transport that was already built, with no transport rebuild.
func TestNewTransport_ResilienceFollowsManager(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recordRT{status: http.StatusInternalServerError}
	rt, err := NewTransport(context.Background(), TransportConfig{Addr: "svc:80", Base: rec}, testCenter(mgr, testInj, testLbMgr))
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	// Unarmed: the manager's executor is a transparent pass-through, so every
	// call reaches the base transport (a 5xx surfaces as an adapter error).
	for range 3 {
		req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
		_, _ = rt.RoundTrip(req)
	}
	before := len(rec.hosts)
	assert.That(t, before).Equal(3)

	// Arm the manager with an error-threshold breaker for the label and push it,
	// exactly as the center does on a config change.
	mgr.ApplyBreaker(resilience.BreakerSettings{Services: []resilience.BreakerService{{
		Service: "http:svc:80",
		Rules: []resilience.BreakerRule{{
			ActionMatch:   matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			BreakerPolicy: resilience.BreakerPolicy{ErrorThreshold: 2},
		}},
	}}})

	// Two consecutive 5xx now trip the breaker; the third call is rejected
	// before it reaches the base transport — no rebuild in between.
	for range 2 {
		req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
		_, _ = rt.RoundTrip(req)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://svc/ping", nil)
	_, err = rt.RoundTrip(req)
	assert.Error(t, err).Matches("circuit")
	assert.That(t, len(rec.hosts)).Equal(before + 2)
}

// Service derivation: explicit Service wins; otherwise the routing identity —
// service-name whenever set, else the direct address.
func TestTransportConfigServiceDerivation(t *testing.T) {
	assert.That(t, TransportConfig{ServiceName: "user-svc"}.service()).Equal("http:user-svc")
	assert.That(t, TransportConfig{Addr: "10.0.0.1:8080", ServiceName: "user-svc"}.service()).Equal("http:user-svc")
	assert.That(t, TransportConfig{Addr: "10.0.0.1:8080"}.service()).Equal("http:10.0.0.1:8080")
	assert.That(t, TransportConfig{Service: "custom", Addr: "10.0.0.1:8080"}.service()).Equal("custom")
}

// testCenter bundles the trio of test authorities into the one center bean
// NewTransport takes.
func testCenter(mgr *resilience.Manager, inj *clientfault.Manager, lb *loadbalance.Manager) *outbound.Runtime {
	ctr := &outbound.Runtime{
		Resilience:  mgr,
		LoadBalance: lb,
		ClientFault: inj,
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		panic(err)
	}
	return ctr
}

// testProp returns the default load-test convention for transport assembly.
func testProp() traffic.Propagator {
	return traffic.NewDefaultPropagator(traffic.DefaultBinding())
}

// transportMetrics counts the calls reported through the runtime's metric seam.
type transportMetrics struct {
	calls int
}

func (m *transportMetrics) Inflight(context.Context, observe.Call, int64) {}

func (m *transportMetrics) Call(context.Context, observe.Call, string, chain.ErrorType, time.Duration) {
	m.calls++
}

func (m *transportMetrics) Attempt(context.Context, observe.Call, string, chain.ErrorType, time.Duration) {
}

func (m *transportMetrics) Fault(context.Context, observe.Call, observe.Fault) {}

// TestNewTransport_DefaultPathEmitsMetricsWithSingleSpan pins the observe split
// on the default transport: the metrics seam receives the call (observe's
// signals layer runs without its own span) while otelhttp remains the one span
// the caller sees.
func TestNewTransport_DefaultPathEmitsMetricsWithSingleSpan(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	ctr := testCenter(testMgr, testInj, testLbMgr)
	m := &transportMetrics{}
	ctr.ClientMetrics = m
	rt, err := NewTransport(context.Background(), TransportConfig{Base: &recordRT{}}, ctr)
	assert.That(t, err).Nil()
	defer func() { _ = rt.Close() }()

	req, err := http.NewRequest(http.MethodGet, "http://example.invalid/ping", nil)
	assert.That(t, err).Nil()
	resp, err := rt.RoundTrip(req)
	assert.That(t, err).Nil()
	_ = resp.Body.Close()

	assert.Number(t, m.calls).Equal(1)
	assert.Number(t, len(exp.GetSpans())).Equal(1)
}
