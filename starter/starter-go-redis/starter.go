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

package StarterGoRedis

import (
	"context"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/cache"
	"go-spring.org/cloud/governance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// The bundled driver is a DEFAULT bean, not a nil fallback: a company
	// Driver bean takes precedence (OnMissingBean), so the constructor below
	// can require one — under gs the Driver is never nil.
	gs.Provide(func() Driver { return DefaultDriver{} }).Condition(gs.OnMissingBean[Driver]()).Caller(1)

	// Register Redis clients as a group, one per entry under "${spring.go-redis}".
	//
	// Every entry registers the family's *gredis.Client over a single-node
	// raw client (sentinel/cluster topologies are out of scope for this
	// starter's first phase).
	gs.Module(gs.OnProperty("spring.go-redis.instances"), func(r gs.BeanProvider, p flatten.Storage) error {
		// Any key an instance does not define falls back to the family-wide
		// "default" bucket: spring.go-redis.default.<k> is the value every
		// instance inherits unless it sets its own.
		p = flatten.WithFallback(p, "spring.go-redis.instances", "spring.go-redis.default")
		return conf.BindEach(p, "${spring.go-redis.instances}", func(name string, c Config) error {
			// Both ctors below leave index 0 (*gs.ContextProvider) to be
			// autowired and bind c explicitly. The Driver param (index 2) is
			// selected by the entry's ${driver} key: unset → the single Driver
			// bean (the company's, or the default registered above); set →
			// that bean name, and naming a bean that does not exist fails
			// loud.
			//
			// There is no Init hook: the ctor assembles the client completely
			// (identity + observation + governance + selection binding) before it
			// returns, so gs only has to know how to DESTROY it.
			r.Provide(newClient,
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.TagArg("${spring.go-redis.instances."+name+".driver:=${spring.go-redis.default.driver:=}}")),
				gs.IndexArg(3, gs.TagArg("${spring.go-redis.instances."+name+".discovery:=${spring.go-redis.default.discovery:=none}}")),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*gredis.Client).Close).Caller(1)
			// Contribute a health indicator for this instance unless the
			// user disabled it (health=false), injecting the
			// client just registered above by name.
			if c.Health {
				r.Provide(func(w *gredis.Client) *health.Indicator {
					return gredis.NewHealth(name, w)
				}, gs.TagArg(name)).Name("redis:" + name).Caller(1)
			}
			// Expose this instance as a cache.Cache (the adapter lives in
			// the family's bytecache (cloud/redis); both modes register a
			// *gredis.Client). Named "go-redis:<name>" — cache.Cache
			// is a shared type across backend starters, so the prefix keeps the
			// (name, type) key unique. Un-injected, the bean never instantiates.
			r.Provide(func(c *gredis.Client, obs cache.Observer) (*cache.Cache, error) {
				return cache.New(gredis.NewByteCache(c), cache.WithObserver(obs))
			}, gs.TagArg(name)).Name("go-redis:" + name).Caller(1)
			return nil
		})
	})
}

// newClient creates a single or sentinel Redis client, wrapped in a [Client].
// The connection-pool metrics ride the family's connpool Observer via a
// sampler ([observePool]) — the same vocabulary starter-redigo's pools emit
// natively — so the family's pool metrics read one way across drivers. The
// per-command span and access log come from the executor loop in the family
// client, which reads the identity the operation builder declares.
//
// disc is the backend the entry's ${discovery} label resolves to in the center's
// discovery directory (nil when the key is unset, sentinel "none", or names
// nothing, and the entry does not use service discovery).
//
// center is the runtime the container injects (nil in a standalone,
// non-gs call) — the family's sole injection point. The Driver reads its
// resilience, fault and loadbalance authorities from the center — not applied to
// the Driver's product afterwards: the
// Driver passes the bundle to [NewClient], which applies the resilience executor
// and binds the pool the Driver built to the loadbalance authority. The client is therefore
// assembled complete in one step, with the resilience manager required: the
// container supplies it via the runtime, so a bundle without one
// fails at construction.
func newClient(ctx *gs.ContextProvider, c Config, d Driver, discoveryLabel string,
	runtime *governance.Runtime) (*gredis.Client, error) {

	if err := validateConfig(c); err != nil {
		return nil, err
	}

	// The client's identity rides on a context derived here: every line below
	// carries it without repeating it. The provider's own context is left
	// alone — that one is the shared application context, not this
	// constructor's.
	cctx := log.WithFields(ctx.Context, log.String("addr", c.Addr))
	log.Debug(cctx, log.TagAppDef, "creating redis client", nil)

	// The wiring tag applies the family-default discovery fallback (discoveryLabel);
	// fold it into the config so the driver reads one label — c.Discovery — and
	// resolves the backend itself, failing construction if it names no bean. "none"
	// is the tag's sentinel for "no backend" and is left as an empty c.Discovery.
	if discoveryLabel != "" && discoveryLabel != "none" {
		c.Discovery = discoveryLabel
	}
	// When service discovery owns the address, a configured addr can never take
	// effect — say so instead of dropping it silently.
	if c.ServiceName != "" && c.Addr != "" {
		log.Warn(cctx, log.TagAppDef, "redis: addr is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("service_name", c.ServiceName))
	}
	// The Driver returns the client complete — identity, observation and
	// governance all applied while it was built. There is no Init hook and
	// nothing runs after this: the bean is finished when the ctor returns.
	w, err := d.CreateClient(ctx.Context, c, runtime)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "redis: create client failed")
		return nil, errutil.Explain(err, "failed to create redis client")
	}
	// Fail fast (opt-in, e.g. ping=true): ping the backend at startup so a
	// misconfigured address or an unreachable server surfaces during boot rather
	// than on the first request. The probe is the same single PING the Actuator
	// health implementation the Actuator indicator uses — and the hooks are
	// already on the raw client the wrapper embeds, which is exactly what
	// "assemble first, then probe" means. A failure abandons the client, so
	// release everything just assembled. With ping unset the probe is skipped
	// and an unreachable server only surfaces on first use.
	if c.Ping {
		pingCtx, cancel := context.WithTimeout(ctx.Context, pingTimeout(c))
		_, err = w.NewCommand("PING").Result(pingCtx)
		cancel()
		if err != nil {
			log.Error(cctx, log.TagAppDef, err, "redis: startup ping failed")
			_ = w.Close()
			return nil, errutil.Explain(err, "redis: startup ping failed")
		}
	}
	log.Info(cctx, log.TagAppDef, "create redis client success")
	return w, nil
}

// validateConfig checks the required fields.
func validateConfig(c Config) error {
	return errutil.RequireAny("redis",
		errutil.Field{Name: "addr", Value: c.Addr},
		errutil.Field{Name: "service-name", Value: c.ServiceName},
	)
}

// pingTimeout picks a bound for the startup probe: the configured DialTimeout
// when set, otherwise a conservative default.
func pingTimeout(c Config) time.Duration {
	if c.Pool.DialTimeout > 0 {
		return c.Pool.DialTimeout
	}
	return 5 * time.Second
}
