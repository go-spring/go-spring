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

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/allegro/bigcache/v3"
	"go-spring.org/cloud/cache"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterBigCache "go-spring.org/starter-bigcache"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

// Service injects the per-instance wrapped clients. bigcache exposes no hook/
// plugin extension point, so per-operation observability is delivered through
// the *Cache wrapper itself: Get/Set/Delete are the wrapper's own methods, and
// the wrapper emits the operation's span and metrics from its observe step -
// there is no executor chain, so nothing else is involved. Inject that type
// rather than the raw *bigcache.BigCache. The raw client is an unexported field
// of the wrapper; the other raw methods (Stats/Len/...) are re-exposed as plain
// delegations.
//
// Cache injects the same `hot` instance through the cache abstraction, exposed
// as the bean "bigcache:hot" - a second face on one cache, not a second cache.
type Service struct {
	Hot   *StarterBigCache.Cache `autowire:"hot"`
	Cold  *StarterBigCache.Cache `autowire:"cold"`
	Evict *StarterBigCache.Cache `autowire:"evict"`

	// The same 1s life-window under two cleaner settings - see Feature 9.
	Cleaned   *StarterBigCache.Cache `autowire:"cleaned"`
	Uncleaned *StarterBigCache.Cache `autowire:"uncleaned"`

	Cache *cache.Cache `autowire:"bigcache:hot"`
}

// webMux is the ServeMux main registers the HTTP handlers on; the Driver
// mounts it on the net/http server.
var webMux *http.ServeMux

// The net/http entry's Server bean (httpsvr.go), named after the entry; its
// Build reads webMux, which main fills in before the application starts.
func init() {
	gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{})
	// One Driver BEAN, so no gs.Module / conf.Bind is needed. Every instance under
	// ${spring.bigcache} names it in its ${driver} key: the starter's bundled
	// DefaultDriver is registered alongside it and is used only by an entry that
	// names nothing else — with both present, an empty key is an ambiguity error.
	// The Observer is injected from the container, the same way DefaultDriver gets
	// it. main creates the driver bean, because it owns the counter the driver
	// reports into.
	removals := &atomic.Int64{}
	gs.Provide(func(obs StarterBigCache.Observer) StarterBigCache.Driver {
		return HookingBigCacheDriver{obs: obs, removals: removals}
	}).Name("hook")

	// The HTTP surface: a ServeMux with the two handlers, mounted by the
	// net/http server's Server bean (httpsvr.go) on ${spring.http.api}.
	mux := http.NewServeMux()
	webMux = mux
	// Define a handler to GET a value from the hot cache.
	mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		v, err := s.Hot.Get(r.Context(), "key")
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write(v)
	})

	// Define a handler to SET a value into the hot cache.
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		if err := s.Hot.Set(r.Context(), "key", []byte("value")); err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})
	smoke.Run(func(ctx context.Context, ts *struct {
		Svc          *Service `autowire:""`
		Addr         string   `value:"${spring.http.api.addr}"`
		ActuatorAddr string   `value:"${spring.actuator.addr}"`
	}) {
		runTest(ctx, ts, removals)
	})

	// Example usage:
	//
	// ~ curl http://127.0.0.1:9090/get
	// Entry not found%
	// ~ curl http://127.0.0.1:9090/set
	// OK%
	// ~ curl http://127.0.0.1:9090/get
	// value%
}

func runTest(ctx context.Context, ts *struct {
	Svc          *Service `autowire:""`
	Addr         string   `value:"${spring.http.api.addr}"`
	ActuatorAddr string   `value:"${spring.actuator.addr}"`
}, removals *atomic.Int64) {
	s := ts.Svc

	// Feature 1: SET/GET on the hot cache.
	if err := s.Hot.Set(ctx, "key", []byte("value")); err != nil {
		smoke.Fail("SET failed: %v", err)
	}
	v, err := s.Hot.Get(ctx, "key")
	if err != nil || string(v) != "value" {
		smoke.Fail("GET failed: err=%v, v=%q", err, v)
	}

	// Feature 2: DELETE + entry-not-found miss.
	if err := s.Hot.Delete(ctx, "key"); err != nil {
		smoke.Fail("DELETE failed: %v", err)
	}
	if _, err := s.Hot.Get(ctx, "key"); !errors.Is(err, bigcache.ErrEntryNotFound) {
		smoke.Fail("expected entry-not-found after delete, got err: %v", err)
	}

	// Feature 3: the second named instance is fully independent — a write to
	// `cold` must not be visible through `hot`, proving multi-instance wiring.
	if err := s.Cold.Set(ctx, "only-cold", []byte("cold-value")); err != nil {
		smoke.Fail("cold SET failed: %v", err)
	}
	if _, err := s.Hot.Get(ctx, "only-cold"); !errors.Is(err, bigcache.ErrEntryNotFound) {
		smoke.Fail("hot must not see cold's key, got err: %v", err)
	}
	cv, err := s.Cold.Get(ctx, "only-cold")
	if err != nil || string(cv) != "cold-value" {
		smoke.Fail("cold GET failed: err=%v, cv=%q", err, cv)
	}

	fmt.Println("Two independent instances:", "hot len:", s.Hot.Len(), "cold:", string(cv))

	// Feature 4: hit/miss statistics. hot has stats-enabled (from the default
	// bucket), so a hit and a miss both show up in Stats() - the read side of
	// cache-effectiveness monitoring.
	_ = s.Hot.Set(ctx, "stat-key", []byte("v"))
	_, _ = s.Hot.Get(ctx, "stat-key")  // hit
	_, _ = s.Hot.Get(ctx, "never-set") // miss
	if st := s.Hot.Stats(); st.Hits == 0 || st.Misses == 0 {
		smoke.Fail("Stats() = %+v, want a hit and a miss recorded", st)
	} else {
		fmt.Println("Hot stats:", "hits:", st.Hits, "misses:", st.Misses)
	}

	// Feature 5: the cache abstraction. The same `hot` instance is also exposed
	// as a *cache.Cache bean named "bigcache:hot": values are JSON-encoded and a
	// miss comes back as cache.ErrMiss. BigCache expires by the instance's
	// life-window alone, so the per-call TTL is ignored - write with a 1s TTL,
	// sleep past it, and the value is still readable.
	if err := s.Cache.Set(ctx, "abstraction", "value", 1); err != nil {
		smoke.Fail("façade SET failed: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	var av string
	if err := s.Cache.Get(ctx, "abstraction", &av); err != nil || av != "value" {
		smoke.Fail("per-call TTL must be ignored: err=%v, av=%v", err, av)
	}
	var absent string
	if err := s.Cache.Get(ctx, "no-such-key", &absent); !errors.Is(err, cache.ErrMiss) {
		smoke.Fail("expected cache.ErrMiss, got err: %v", err)
	}

	// Feature 5b: read-through with in-flight coalescing. Load calls the source
	// once on a miss and writes the result back through the same Cache; the
	// next read is a hit and never reaches the source. The coalescing state
	// lives on the Cache bean itself, so there is no second object to inject.
	loads := 0
	src := func(context.Context) (string, error) {
		loads++
		return "from-source", nil
	}
	got, err := cache.Load[string](ctx, s.Cache, "read-through", 1, src)
	if err != nil || got != "from-source" || loads != 1 {
		smoke.Fail("read-through miss must load once: err=%v, got=%v", err, got)
	}
	got, err = cache.Load[string](ctx, s.Cache, "read-through", 1, src)
	if err != nil || got != "from-source" || loads != 1 {
		smoke.Fail("read-through hit must not load: err=%v, got=%v", err, got)
	}
	fmt.Println("Read-through:", got, "loads:", loads)

	// Feature 6: eviction under a hard cap, asserted from both sides. `evict` is
	// capped at 1MB, so 4000 entries of 900B cannot all be resident: bigcache
	// drops the oldest as room runs out, and the OnRemove hook installed by the
	// custom Driver (driver.go) fires for each drop.
	big := make([]byte, 900)
	for i := range 4000 {
		if err := s.Evict.Set(ctx, fmt.Sprintf("k-%d", i), big); err != nil {
			smoke.Fail("evict SET failed: %v", err)
		}
	}
	if n := s.Evict.Len(); n >= 4000 {
		smoke.Fail("hard cap never evicted: %d entries resident", n)
	} else {
		fmt.Println("Eviction: 4000 written,", n, "resident")
	}
	if n := removals.Load(); n == 0 {
		smoke.Fail("OnRemove never fired - the Driver's hook is not wired")
	} else {
		fmt.Println("OnRemove fired", n, "times")
	}

	// Feature 7: the HTTP surface registered in main, served by the net/http
	// server (starter-http/server) on ${spring.http.api.addr}.
	base := "http://" + ts.Addr
	smoke.Get(base + "/set").AssertBody("OK")
	smoke.Get(base + "/get").AssertBody("value")
	fmt.Println("HTTP: /set then /get round-trip OK")

	// Feature 8: the rest of the cache surface. Only Get/Set/Delete are observed
	// (see USAGE 2.2); everything else the raw cache exposes is re-exposed as a
	// plain pass-through, and these are the ones with real uses.
	for i := range 100 {
		if err := s.Cold.Set(ctx, fmt.Sprintf("bulk-%d", i), []byte("v")); err != nil {
			smoke.Fail("bulk SET failed: %v", err)
		}
	}
	entries := s.Cold.Len()
	if entries < 100 {
		smoke.Fail("Len() = %d after 100 writes", entries)
	}
	// Iterator walks every live entry: SetNext advances, Value returns the entry
	// the iterator now points at.
	seen := 0
	for it := s.Cold.Iterator(); it.SetNext(); {
		if _, err := it.Value(); err != nil {
			smoke.Fail("iterator Value: %v", err)
		}
		seen++
	}
	if seen != entries {
		smoke.Fail("Iterator saw %d entries, Len() says %d", seen, entries)
	}
	fmt.Println("Surface: Len", entries, "Iterator", seen)

	// Feature 9: what life-window does - and does not do. Both instances hold a 1s
	// life-window; only clean-window differs. Get never checks an entry's age:
	// life-window marks it stale, and the cleaner is what removes it. So after
	// waiting past the window, one instance has stopped serving the entry while
	// the other still serves it.
	if err := s.Cleaned.Set(ctx, "stale", []byte("v")); err != nil {
		smoke.Fail("cleaned SET failed: %v", err)
	}
	if err := s.Uncleaned.Set(ctx, "stale", []byte("v")); err != nil {
		smoke.Fail("uncleaned SET failed: %v", err)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := s.Cleaned.Get(ctx, "stale"); !errors.Is(err, bigcache.ErrEntryNotFound) {
		smoke.Fail("cleaned: an entry past its life-window is still served (err: %v)", err)
	}
	if v, err := s.Uncleaned.Get(ctx, "stale"); err != nil || string(v) != "v" {
		smoke.Fail("uncleaned: want the stale value still served: err=%v, v=%q", err, v)
	}
	fmt.Println("life-window: with a cleaner the stale entry is gone; without one Get still serves it")
	verifyObservability(ts.ActuatorAddr)
}
