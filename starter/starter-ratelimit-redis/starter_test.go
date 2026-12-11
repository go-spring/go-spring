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
	"strings"
	"testing"

	"go-spring.org/cloud/governance/capability/ratelimit"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-redigo"
	"go-spring.org/stdlib/flatten"
)

// TestWiring_MissingClientNameFailsStartup pins the fail-fast contract: a
// present block with an empty client, and an absent block, both refuse to wire.
// The empty case is caught by the field's expr (which names Config.Client, not
// the full property path); the absent case is caught by the required tag, which
// does name the property. The test binds through the same conf.Bind call the
// module body runs, so it pins the contract without starting a container.
func TestWiring_MissingClientNameFailsStartup(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{
		"spring.redis-ratelimit.client": "",
	}))
	err := conf.Bind(p, &Config{}, "${spring.redis-ratelimit}")
	if err == nil {
		t.Fatal("an empty client name must fail wiring")
	}
	if !strings.Contains(err.Error(), "Config.Client") {
		t.Fatalf("error %q does not name the client field", err.Error())
	}

	// No client key at all: the required value tag rejects it, and the message
	// still names the property.
	p = flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{}))
	err = conf.Bind(p, &Config{}, "${spring.redis-ratelimit}")
	if err == nil {
		t.Fatal("a missing client name must fail wiring")
	}
	if !strings.Contains(err.Error(), "spring.redis-ratelimit.client") {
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
			t.Fatal("without spring.redis-ratelimit the redis kind may not be contributed")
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
		app.Property("spring.redis.cache.backend", "redigo")
		app.Property("spring.redis.cache.addr", "127.0.0.1:6379")
		app.Property("spring.redis-ratelimit.client", "cache")
	}).RunTest(t, func(ts *struct {
		Factory  *ratelimit.Factory        `autowire:""`
		Provider *gredis.RateLimitProvider `autowire:"redis"`
	}) {
		if ts.Factory == nil {
			t.Fatal("the limiter factory must be wired")
		}
		// The bean is the concrete provider, exported as ratelimit.Provider.
		if ts.Provider == nil || ts.Provider.Client == nil {
			t.Fatal("the redis provider bean must resolve as *gredis.RateLimitProvider with its open Client field")
		}
		if _, err := ts.Factory.NewLimiter(gredis.TokenBucketLimiter, "api"); err != nil {
			t.Fatalf("the redis store must be registered: %v", err)
		}
	})
}
