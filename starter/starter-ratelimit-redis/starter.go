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

// Package StarterRatelimitRedis contributes a [ratelimit.Provider] backed
// by Redis — the store the rate-limit stage of a [chain.Executor] spends — so
// one budget per scope covers every replica instead of each replica counting its
// own.
//
// Nothing to step aside for: without this starter the process contributes NO
// counter store, and each executor counts in a budget of its own (one budget per
// service label, since the manager builds one executor per label).
// Contributing this one is the whole switch — the bundled driver bean
// injects whatever store the container holds, so every executor it builds, the
// bundled "default" as much as any other backend, spends the shared budget.
// Only the WIDTH of a budget changes, never what it covers: the scope is still
// the target's label.
//
// The block lives at ${spring.redis-ratelimit}: the name says both the
// capability (rate limiting) and the implementation (Redis), and fixes the one
// shared counter store per process — the strategy rules select by kind. It reuses the
// *gredis.Client bean a redis starter publishes under spring.redis.<client> (it
// is injected as a Lazy slot):
//
//	import _ "go-spring.org/starter-ratelimit-redis"
//	# spring.redis-ratelimit.client=cache
//
// The rate-limit knobs themselves (rate-limit/burst/algorithm/window/
// rate-limit-max-wait) are ratelimit.Policy fields on the governance rule
// document, not starter configuration: this starter only decides WHERE the
// counters live.
//
// The executor/breaker/retry driver is untouched — rejecting or queueing
// over-limit calls stays the executor's job, and no route argument or per-route
// switch is involved.
package StarterRatelimitRedis

import (
	"context"

	"go-spring.org/cloud/governance/capability/ratelimit"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("ratelimit-redis",
		starter.Kind("redis-ratelimit"),
		starter.Claims("${spring.redis-ratelimit}", ""),
		starter.Config[Config](),
	)

	// The block's presence is the switch: the module's condition gates the
	// contribution, and the body binds the block before providing the bean. An
	// imported but unconfigured starter contributes nothing, so each executor
	// keeps counting in its own budget — limiting stays per-replica until the
	// application asks for a shared one.
	gs.Module(gs.OnProperty("spring.redis-ratelimit"), func(r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.redis-ratelimit}"); err != nil {
			return err
		}
		log.Debug(context.Background(), log.TagAppDef, "contributing redis rate-limit counters", func() []log.Field {
			return []log.Field{log.String("client", c.Client)}
		})
		// TagArg names the *gredis.Client bean — the seam that ties the limiter to
		// one Redis instance. It arrives as a Lazy slot because the client's own
		// governance needs this provider (the store rides the governed path), so a
		// direct *gredis.Client parameter would be a construction cycle: the slot is
		// recorded now and filled once wiring completes. Algorithms() lists the
		// kinds a rule may name ("redis:token-bucket"). The bean is named after the
		// PROVIDER, not its algorithm: one provider may export several algorithms,
		// and the factory indexes them by Algorithms(), not by bean name.
		r.Provide(func(client gs.Lazy[*gredis.Client]) (*gredis.RateLimitProvider, error) {
			return gredis.NewRateLimitProvider(client)
		}, gs.TagArg(c.Client)).Name("redis").
			As[ratelimit.Provider]().
			Caller(1)
		return nil
	})
}
