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

import (
	"context"
	"strings"
	"testing"

	"errors"
	"github.com/redis/go-redis/v9"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-go-redis"
	"go-spring.org/stdlib/flatten"
)

// lazyClient is a filled [gredis.LazyClient] for tests.
type lazyClient struct{ c *gredis.Client }

func (s lazyClient) Get() *gredis.Client { return s.c }
func (s lazyClient) IsSet() bool         { return s.c != nil }

// bareTerminal adapts a raw go-redis client as a family Terminal whose every
// seam (Do/Batch) runs bare commands — construction for tests only.
type bareTerminal struct{ cli redis.UniversalClient }

func (b bareTerminal) Do(ctx context.Context, _ string, c *gredis.CmdBase) error {
	v, err := b.cli.Do(ctx, append([]any{c.Cmd()}, c.Args()...)...).Result()
	c.SetResult(v, err)
	return err
}
func (b bareTerminal) Batch(ctx context.Context, _ string, cmds []*gredis.CmdBase) error {
	pipe := b.cli.Pipeline()
	ran := make([]*redis.Cmd, 0, len(cmds))
	for _, c := range cmds {
		ran = append(ran, pipe.Do(ctx, append([]any{c.Cmd()}, c.Args()...)...))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	for i, c := range cmds {
		v, err := ran[i].Result()
		if errors.Is(err, redis.Nil) {
			c.SetResult(nil, nil)
			continue
		}
		if err != nil {
			return err
		}
		c.SetResult(v, nil)
	}
	return nil
}
func (b bareTerminal) Close() error              { return nil }
func (b bareTerminal) Stats() connpool.PoolStats { return connpool.PoolStats{} }

// store is a test handle that binds a scope to the factory the starter
// contributes, so the tests keep a scope-shaped Allow.
type store struct{ f ratelimit.Provider }

func (s store) Allow(ctx context.Context, scope string, spec ratelimit.Policy, n int) (bool, error) {
	lim, err := s.f.New(gredis.TokenBucketLimiter, scope)
	if err != nil {
		return false, err
	}
	return lim.Allow(ctx, spec, n)
}

// rlTestRuntime builds the minimal governance runtime the family constructor
// derives its executor from.
func rlTestRuntime() *governance.Runtime {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		panic(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		panic(err)
	}
	return &governance.Runtime{
		Resilience:  res,
		ClientFault: clientfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
}

// newStore builds the family provider over cli — the same factory the starter
// contributes once its thin adapter wraps the client bean. Two stores over one
// server (and two clients) stand in for two replicas: each counts nothing
// locally, both spend the same Redis budget.
func newStore(t *testing.T, cli redis.UniversalClient) store {
	t.Helper()
	c := gredis.NewClient(rlTestRuntime(), gredis.ClientConfig{System: "redis", Service: "redis:test"}, bareTerminal{cli})
	f, err := gredis.NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatalf("NewRateLimitProvider: %v", err)
	}
	return store{f: f}
}

// TestWiring_MissingClientNameFailsStartup pins the fail-fast contract: a
// present block with an empty client, and an absent block, both refuse to wire.
// The empty case is caught by the field's expr (which names Config.Client, not
// the full property path); the absent case is caught by the required tag, which
// does name the property. setup returns before touching the BeanProvider on
// that path, so passing nil is safe.
func TestWiring_MissingClientNameFailsStartup(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{
		"spring.ratelimit.redis.client": "",
	}))
	err := setup(nil, p)
	if err == nil {
		t.Fatal("an empty client name must fail wiring")
	}
	if !strings.Contains(err.Error(), "Config.Client") {
		t.Fatalf("error %q does not name the client field", err.Error())
	}

	// No key at all: the required value tag rejects it, and the message still
	// names the property.
	p = flatten.NewPropertiesStorage(flatten.NewProperties(nil))
	err = setup(nil, p)
	if err == nil {
		t.Fatal("a missing client name must fail wiring")
	}
	if !strings.Contains(err.Error(), "spring.ratelimit.redis.client") {
		t.Fatalf("error %q does not name the missing property", err.Error())
	}
}

// TestWiring_NoBlockContributesNoStore pins the opt-in: an imported but
// unconfigured starter contributes no Redis kind. The process-local kinds are
// still there (ratelimit's own starter registers them), so a rule that names
// none of this starter's kinds stays local.
func TestWiring_NoBlockContributesNoStore(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {}).RunTest(t, func(ts *struct {
		Factories *ratelimit.Factory `autowire:"?"`
	}) {
		if ts.Factories == nil {
			t.Fatal("the container must contribute the collected limiter kinds")
		}
		if _, err := ts.Factories.NewLimiter(gredis.TokenBucketLimiter, "api"); err == nil {
			t.Fatal("without spring.ratelimit.redis the redis kind may not be contributed")
		}
		if _, err := ts.Factories.NewLimiter(ratelimit.TokenBucketAlgorithm, "api"); err != nil {
			t.Fatal("the built-in process-local kind must still be contributed")
		}
	})
}

// TestWiring_CycleWithRedisClientStarter pins the DI cycle fix end to end: a
// redis client starter plus this store used to be a construction cycle (the
// client's governance needs the limiter factory, whose provider needed the
// client). The provider now takes its client as a Lazy slot, so both wire and
// the store can still build limiters.
func TestWiring_CycleWithRedisClientStarter(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		// Production wiring: do not swallow construction failures.
		app.Property("spring.force-autowire-is-nullable", "false")
		app.Property("spring.go-redis.instances.cache.addr", "127.0.0.1:6379")
		app.Property("spring.ratelimit.redis.client", "cache")
	}).RunTest(t, func(ts *struct {
		Factory *ratelimit.Factory `autowire:""`
	}) {
		if ts.Factory == nil {
			t.Fatal("the limiter factory must be wired")
		}
		if _, err := ts.Factory.NewLimiter(gredis.TokenBucketLimiter, "api"); err != nil {
			t.Fatalf("the redis store must be registered: %v", err)
		}
	})
}
