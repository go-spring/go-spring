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
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/spring/gs"
)

// countingObserver wraps an Observer to count failed route compiles.
type countingObserver struct {
	Observer
	reloadErrors atomic.Int64
}

func (o *countingObserver) ReloadError(ctx context.Context) { o.reloadErrors.Add(1) }

// newTestTable builds a RouteTable without the container, enough for
// routeFor: direct http upstreams need no discovery or wrappers.
func newTestTable(t *testing.T) *RouteTable {
	t.Helper()
	lbMgr := mustLbManager(t)
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	obs, err := NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	tbl := &RouteTable{
		ctx:       context.Background(),
		obs:       obs,
		ctr:       nil, // no governance: the center's methods are nil-safe, giving observed pass-throughs
		lbMgr:     lbMgr,
		factories: factories,
		scopes:    newScopeStore(factories),
	}
	return tbl
}

func directRoute(target string) RouteRaw {
	var r RouteRaw
	r.Upstream.Target = target
	return r
}

func TestRouteOrderPriorityThenID(t *testing.T) {
	raw := map[string]RouteRaw{
		"a-first":    directRoute("http://127.0.0.1:19000"), // id sorts first, no priority
		"b-catchall": {Priority: 10, Upstream: directRoute("http://127.0.0.1:19000").Upstream},
		"c-second":   {Priority: 5, Upstream: directRoute("http://127.0.0.1:19000").Upstream},
		"d-tie":      {Priority: 10, Upstream: directRoute("http://127.0.0.1:19000").Upstream}, // ties with b-catchall -> id order
	}
	var got []string
	for _, k := range sortedRouteKeys(raw) {
		got = append(got, k.id)
	}
	want := []string{"b-catchall", "d-tie", "c-second", "a-first"} // priority desc, id asc within ties
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("route order = %v, want %v", got, want)
	}
}

func TestRouteOrderDefaultUnchanged(t *testing.T) {
	raw := map[string]RouteRaw{}
	for _, id := range []string{"delta", "alpha", "charlie"} {
		raw[id] = directRoute("http://127.0.0.1:19000")
	}
	var got []string
	for _, k := range sortedRouteKeys(raw) {
		got = append(got, k.id)
	}
	want := "alpha,charlie,delta"
	if strings.Join(got, ",") != want {
		t.Fatalf("route order = %v, want %s", got, want)
	}
}

func TestRouteForRecompilesOnlyOnRawChange(t *testing.T) {
	tbl := newTestTable(t)
	raw := directRoute("http://127.0.0.1:19000")
	first := tbl.routeFor("api", raw)
	if first == nil {
		t.Fatal("initial route failed to compile")
	}
	if again := tbl.routeFor("api", raw); again != first {
		t.Fatal("unchanged raw recompiled the route")
	}
	changed := directRoute("http://127.0.0.1:19001")
	next := tbl.routeFor("api", changed)
	if next == nil || next == first {
		t.Fatal("changed raw did not recompile the route")
	}
}

func TestBadRouteKeepsPreviousAndIsIsolated(t *testing.T) {
	tbl := newTestTable(t)
	obs := &countingObserver{Observer: tbl.obs}
	tbl.obs = obs

	good := directRoute("http://127.0.0.1:19000")
	prev := tbl.routeFor("api", good)
	if prev == nil {
		t.Fatal("initial route failed to compile")
	}

	bad := directRoute("ftp://127.0.0.1:19000")
	// The bad edit keeps serving the previous compiled version and is not
	// retried for the same raw value.
	if got := tbl.routeFor("api", bad); got != prev {
		t.Fatal("bad edit did not keep the previous compiled route")
	}
	if got := tbl.routeFor("api", bad); got != prev {
		t.Fatal("bad raw recompile changed the kept route")
	}
	if got := obs.reloadErrors.Load(); got != 1 {
		t.Fatalf("bad raw recorded %d compile errors, want 1", got)
	}

	// Another route still compiles and serves; a never-good route just stays
	// unavailable.
	if other := tbl.routeFor("other", directRoute("http://127.0.0.1:19002")); other == nil {
		t.Fatal("bad route blocked another route")
	}
	if fresh := tbl.routeFor("fresh", bad); fresh != nil {
		t.Fatal("a never-compiled bad route returned a route")
	}
	if got := obs.reloadErrors.Load(); got != 2 {
		t.Fatalf("second bad route recorded %d compile errors, want 2", got)
	}
	// Fixing the bad route compiles it on the next use.
	fixed := tbl.routeFor("fresh", directRoute("http://127.0.0.1:19003"))
	if fixed == nil {
		t.Fatal("fixed route did not compile")
	}
}

func TestRouteOrderReusesOrderAndPrunesDeletedRoutes(t *testing.T) {
	tbl := newTestTable(t)
	raw := map[string]RouteRaw{
		"api":   directRoute("http://127.0.0.1:19000"),
		"old":   directRoute("http://127.0.0.1:19001"),
		"other": directRoute("http://127.0.0.1:19002"),
	}
	for id, r := range raw {
		if tbl.routeFor(id, r) == nil {
			t.Fatalf("route %q failed to compile", id)
		}
	}

	key := func(keys []routeOrderKey, id string) int {
		for i, k := range keys {
			if k.id == id {
				return i
			}
		}
		t.Fatalf("route %q missing from order", id)
		return -1
	}

	first := tbl.routeOrder(raw)
	var got []string
	for _, k := range first {
		got = append(got, k.id)
	}
	if strings.Join(got, ",") != "api,old,other" {
		t.Fatalf("route order = %v", got)
	}
	again := tbl.routeOrder(raw)
	if len(again) == 0 || &again[0] != &first[0] {
		t.Fatal("unchanged raw did not reuse cached order")
	}

	// A priority change rebuilds the order.
	old := raw["old"]
	old.Priority = 10
	raw["old"] = old
	reordered := tbl.routeOrder(raw)
	if reordered[0].id != "old" {
		t.Fatalf("priority change did not reorder: %v", reordered)
	}

	// Removing a route rebuilds the order and drops its entry.
	delete(raw, "old")
	afterDelete := tbl.routeOrder(raw)
	if afterDelete[key(afterDelete, "api")].id != "api" {
		t.Fatal("api missing after delete rebuild")
	}
	if _, ok := tbl.entries.Load("old"); ok {
		t.Fatal("deleted route entry was not pruned")
	}
	if _, ok := tbl.entries.Load("api"); !ok {
		t.Fatal("surviving route entry was pruned")
	}
}

func TestRouteForConcurrent(t *testing.T) {
	tbl := newTestTable(t)
	raws := []RouteRaw{
		directRoute("http://127.0.0.1:19000"),
		directRoute("http://127.0.0.1:19001"),
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if r := tbl.routeFor("api", raws[(g+i)%len(raws)]); r == nil {
					t.Errorf("routeFor returned nil")
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestParseFilterTokenRejectsReservedChars(t *testing.T) {
	for _, spec := range []string{
		"addRequestHeader(X-Foo,a(b))",
		"addRequestHeader(X-Foo,a)b",
		"prefixPath(a(b)",
	} {
		if _, err := splitFilters(spec); err == nil {
			t.Fatalf("splitFilters(%q): expected error", spec)
		}
	}
	// A paren inside a balanced token reaches the value check and names the
	// alternatives explicitly.
	if _, err := splitFilters("addRequestHeader(X-Foo,a(b))"); err == nil ||
		!strings.Contains(err.Error(), "no escape") {
		t.Fatalf("expected 'no escape' guidance, got %v", err)
	}
}

func TestParseFilterTokenAcceptsPlainValues(t *testing.T) {
	toks, err := splitFilters("stripPrefix(1),addRequestHeader(X-From,gw),requestId()")
	if err != nil {
		t.Fatalf("splitFilters: %v", err)
	}
	if len(toks) != 3 || toks[0].name != "stripPrefix" || toks[1].args[1] != "gw" || len(toks[2].args) != 1 {
		t.Fatalf("unexpected tokens: %+v", toks)
	}
}

// TestRouteTableWarmsWithoutServerAddr pins that the route table initializes
// in its Init, independent of the conditionally registered server bean: with no
// spring.gateway.server.addr the gateway.health indicator must still report UP
// once the table is compiled, instead of staying DOWN forever.
func TestRouteTableWarmsWithoutServerAddr(t *testing.T) {
	gs.RunTest(t, func(ts *struct {
		Health *health.Indicator `autowire:"gateway.health"`
	}) {
		if ts.Health == nil {
			t.Fatal("gateway.health bean not registered")
		}
		if err := ts.Health.Probe(context.Background()); err != nil {
			t.Fatalf("gateway health without server addr = %v, want UP", err)
		}
	})
}

// The per-route governance registration used to be reconciled (bound and
// detached) on every recompile. It is now established ONCE, when the chain is
// built, and the chain itself is cached per route id across recompiles —
// registration is one-way (see loadbalance.Manager.Chain) means a fresh chain per
// edit would strand the old registration and pin a discarded chain for the life
// of the process. The cache
// is exercised through [RouteTable.chainFor], which needs a live discovery
// backend, so the invariant is covered by the examples/basic/ smoke and the loadbalance
// package rather than here.
