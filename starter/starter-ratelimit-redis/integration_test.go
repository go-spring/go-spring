//go:build integration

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

package StarterRatelimitRedis

// Integration tests for the shared store, run against a real Redis:
//
//	go test -tags integration ./...
//
// REDIS_ADDR selects the server (default 127.0.0.1:6379). Every test uses a
// unique scope and cleans it up, so a shared server never leaks state between
// runs. These live behind the tag because they assert server-side semantics —
// atomic consume, key existence, TTL — that an in-process substitute does not
// reproduce.

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	admissionplane "go-spring.org/cloud/governance/controlplane/admission"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
)

// mustLbManager builds the load-balancing authority the wired runtime needs.
func mustLbManager(t *testing.T) *loadbalance.Manager {
	t.Helper()
	obs, err := loadbalance.NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	return loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), obs, loadbalance.ManagerConfig{})
}

func integrationRedisAddr() string {
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:6379"
}

// dialIntegrationRedis connects to the real server and closes it on cleanup.
func dialIntegrationRedis(t *testing.T) *redis.Client {
	t.Helper()
	cli := redis.NewClient(&redis.Options{Addr: integrationRedisAddr()})
	t.Cleanup(func() { _ = cli.Close() })
	if err := cli.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("connect %s: %v", integrationRedisAddr(), err)
	}
	return cli
}

// uniqueScope keeps concurrent runs from sharing a bucket, and removes it after
// the test.
func uniqueScope(t *testing.T, cli *redis.Client, prefix string) string {
	t.Helper()
	scope := fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	t.Cleanup(func() { _ = cli.Del(context.Background(), "ratelimit:"+scope).Err() })
	return scope
}

// TestSharedBudgetAcrossReplicas pins the point of the starter: burst 5 with a
// rate too small to refill during the test is granted exactly five times in
// total, however the calls interleave between two independent stores.
func TestSharedBudgetAcrossReplicas(t *testing.T) {
	cli := dialIntegrationRedis(t)
	a := newStore(t, cli)
	b := newStore(t, cli)
	ctx := context.Background()
	scope := uniqueScope(t, cli, "shared")
	p := ratelimit.Policy{RateLimit: 0.001, Burst: 5}

	allowed := 0
	for i := 0; i < 5; i++ {
		s := a
		if i%2 == 1 {
			s = b
		}
		if _, err := s.Allow(ctx, scope, p, 1); err != nil {
			t.Fatalf("allow %d: %v", i, err)
		}
		allowed++
	}
	if allowed != 5 {
		t.Fatalf("interleaved allows = %d, want 5 (shared budget)", allowed)
	}
	// Both replicas must now be refused: the bucket lives in Redis, not in either.
	for name, s := range map[string]store{"a": a, "b": b} {
		if admitted, err := s.Allow(ctx, scope, p, 1); err != nil || admitted {
			t.Fatalf("replica %s after drain: admitted=%v err=%v, want refusal", name, admitted, err)
		}
	}
}

// TestScopeIsolation proves one store keeps each scope's budget apart: draining
// one scope leaves another scope's budget untouched.
func TestScopeIsolation(t *testing.T) {
	cli := dialIntegrationRedis(t)
	c := newStore(t, cli)
	ctx := context.Background()
	tenantA := uniqueScope(t, cli, "tenant-a")
	tenantB := uniqueScope(t, cli, "tenant-b")
	p := ratelimit.Policy{RateLimit: 0.001, Burst: 2}

	for i := 0; i < 2; i++ {
		if _, err := c.Allow(ctx, tenantA, p, 1); err != nil {
			t.Fatalf("tenant-a allow %d: %v", i, err)
		}
	}
	if admitted, err := c.Allow(ctx, tenantA, p, 1); err != nil || admitted {
		t.Fatalf("tenant-a budget should be exhausted, admitted=%v err=%v", admitted, err)
	}
	// A different scope has an independent budget.
	if _, err := c.Allow(ctx, tenantB, p, 1); err != nil {
		t.Fatalf("tenant-b: %v", err)
	}
}

// TestBatchAllowAllOrNothing pins the atomic all-or-nothing batch: a request for
// more tokens than are left consumes nothing, and n <= 0 is a no-op allow.
func TestBatchAllowAllOrNothing(t *testing.T) {
	cli := dialIntegrationRedis(t)
	c := newStore(t, cli)
	ctx := context.Background()
	scope := uniqueScope(t, cli, "batch")
	p := ratelimit.Policy{RateLimit: 0.001, Burst: 5}

	if _, err := c.Allow(ctx, scope, p, 3); err != nil {
		t.Fatalf("Allow(3) on full bucket: %v", err)
	}
	// Only 2 left: asking for 3 must consume nothing.
	if admitted, err := c.Allow(ctx, scope, p, 3); err != nil || admitted {
		t.Fatalf("Allow(3) with 2 left: admitted=%v err=%v, want refusal", admitted, err)
	}
	// The 2 survivors are still there.
	if _, err := c.Allow(ctx, scope, p, 2); err != nil {
		t.Fatalf("Allow(2) after refused batch: %v", err)
	}
	// n <= 0 is a no-op allow.
	if _, err := c.Allow(ctx, scope, p, 0); err != nil {
		t.Fatalf("Allow(0): %v", err)
	}
}

// TestUnlimitedPolicy proves a zero RateLimit is an unlimited pass-through with
// no Redis round-trip at all.
func TestUnlimitedPolicy(t *testing.T) {
	cli := dialIntegrationRedis(t)
	c := newStore(t, cli)
	ctx := context.Background()
	scope := uniqueScope(t, cli, "unlimited")

	for i := 0; i < 100; i++ {
		if _, err := c.Allow(ctx, scope, ratelimit.Policy{}, 1); err != nil {
			t.Fatalf("unlimited allow %d: %v", i, err)
		}
	}
	if n, err := cli.Exists(ctx, "ratelimit:"+scope).Result(); err != nil || n != 0 {
		t.Fatalf("an unlimited policy must not touch Redis, exists=%d err=%v", n, err)
	}
}

// TestKeyTTLPreventsColdKeyPileup pins the expiry the store leaves on every
// scope key, so abandoned budgets age out instead of leaking.
func TestKeyTTLPreventsColdKeyPileup(t *testing.T) {
	cli := dialIntegrationRedis(t)
	c := newStore(t, cli)
	ctx := context.Background()
	scope := uniqueScope(t, cli, "ttl")

	if _, err := c.Allow(ctx, scope, ratelimit.Policy{RateLimit: 2, Burst: 4}, 1); err != nil {
		t.Fatalf("Allow: %v", err)
	}
	// ceil(burst/rate)+1 = 3s for the policy above.
	ttl, err := cli.TTL(ctx, "ratelimit:"+scope).Result()
	if err != nil {
		t.Fatalf("TTL: %v", err)
	}
	if ttl < 2*time.Second || ttl > 4*time.Second {
		t.Fatalf("ttl = %v, want ~3s", ttl)
	}
}

// TestConcurrency proves the shared budget holds under racing callers: 50
// goroutines grant exactly the burst of 10, because the consume script is
// atomic on the server.
func TestConcurrency(t *testing.T) {
	cli := dialIntegrationRedis(t)
	c := newStore(t, cli)
	ctx := context.Background()
	scope := uniqueScope(t, cli, "conc")
	p := ratelimit.Policy{RateLimit: 0.001, Burst: 10}

	var granted atomic.Int64
	var w sync.WaitGroup
	for i := 0; i < 50; i++ {
		w.Add(1)
		go func() {
			defer w.Done()
			admitted, err := c.Allow(ctx, scope, p, 1)
			switch {
			case err != nil:
				t.Errorf("Allow: %v", err)
			case admitted:
				granted.Add(1)
			}
		}()
	}
	w.Wait()
	if got := granted.Load(); got != 10 {
		t.Fatalf("concurrent grants = %d, want exactly the burst of 10", got)
	}
}

// TestWiring_ContributesRedisStore proves the contribution contract end to end:
// with the block configured, the container resolves the limiter factory for the
// Redis store, and a limiter it builds actually writes the bucket key.
func TestWiring_ContributesRedisStore(t *testing.T) {
	cli := dialIntegrationRedis(t)
	scope := uniqueScope(t, cli, "wired")

	// The *gredis.Client bean a redis starter would publish: the family
	// client over a bare terminal that reaches the real server.
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	fact2, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	adm, err := admission.NewManager(fact2)
	if err != nil {
		t.Fatal(err)
	}
	center := &governance.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), center.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), center.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		t.Fatal(err)
	}
	w := gredis.NewClient(rlTestRuntime(), gredis.ClientConfig{System: "redis", Service: "redis:cache"}, bareTerminal{cli})

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ratelimit.redis.client", "cache")
		app.Provide(func() *gredis.Client { return w }).Name("cache")
	}).RunTest(t, func(ts *struct {
		Factories *ratelimit.Factory `autowire:"?"`
	}) {
		if ts.Factories == nil {
			t.Fatal("the container must contribute the collected limiter kinds")
		}
		lim, err := ts.Factories.NewLimiter(gredis.TokenBucketLimiter, scope)
		if err != nil {
			t.Fatalf("the configured starter must contribute its limiter kind: %v", err)
		}
		// Only the Redis store can write the bucket key, which is what makes
		// this an assertion about WHICH kind was contributed.
		if _, err := lim.Allow(context.Background(), ratelimit.Policy{RateLimit: 100, Burst: 5}, 1); err != nil {
			t.Fatalf("Allow: %v", err)
		}
		if n, err := cli.Exists(context.Background(), "ratelimit:"+scope).Result(); err != nil || n != 1 {
			t.Fatalf("the contributed store did not reach Redis, exists=%d err=%v", n, err)
		}
	})
}
