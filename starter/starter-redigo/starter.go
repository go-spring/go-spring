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

// Package StarterRedigo registers the redigo (gomodule/redigo) Redis client as a
// go-spring starter. Each "${spring.redis.<name>}" entry declaring
// backend=redigo becomes one pooled client bean; the prefix is the capability,
// so another Redis backend may share the table. The pool is wrapped by Pool,
// which layers
// observability (trace/metric/access log, see observe.go) and resilience
// (rate-limit / circuit-breaker / retry / timeout via the resilience executor)
// onto every command. Each pool is also exposed as a cache.Cache bean named
// "redigo:<name>".
package StarterRedigo

import (
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/cache"
	"go-spring.org/cloud/governance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes. The redis family prefix is
	// shared with other backends, so the claim carries this starter's backend
	// value.
	starter.Component("redigo",
		starter.Kind("redis"),
		starter.Claims("${spring.redis}", "redigo"),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an application
	// that contributes its own names it in the entry's ${driver} key; nothing is
	// displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Caller(1)

	// Register one Redis client per entry under "${spring.redis}" whose `backend`
	// is redigo. The prefix is the CAPABILITY: callers inject the neutral
	// cloud/redis Client, so the implementation is a value of the entry and a
	// second redis backend could share this table. conf.BindByBackend scans the
	// table first and binds ONLY the claimed subtrees. A gs.Module (rather than
	// gs.Group) is used so each instance's pool bean can be paired with a
	// health.Indicator registered under the same name — and to attach the
	// file:line of this registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.redis"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.redis}", "redigo")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			// This ctor is the gs entry: it takes the *gs.ContextProvider,
			// the instance name and the bound Config, then dispatches to the injected Driver, which
			// owns the whole assembly. The Driver param (index 3) is selected
			// by the entry's ${driver} key: unset → the single Driver bean (the
			// company's, or the default registered above); set → that bean
			// name, and naming a bean that does not exist fails loud.
			//
			// The runtime (index 4) is the family's sole injection point: it
			// hands out the resilience/fault/loadbalance authorities.
			r.Provide(
				newClient,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).Destroy((*gredis.Client).Close).Caller(1)

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false), injecting the pool just
			// registered above by name.
			if c.Health {
				r.Provide(func(w *gredis.Client) *health.Indicator {
					return gredis.NewHealth(name, w)
				}, gs.TagArg(name)).Name("redigo:" + name).Caller(1)
			}
			// Expose this instance as a cache.Cache (the adapter lives in
			// this package's bytecache.go). Named "redigo:<name>" — cache.Cache is
			// a shared type across backend starters, so the prefix keeps the
			// (name, type) key unique. Un-injected, the bean never instantiates.
			r.Provide(func(w *gredis.Client, obs cache.Observer) (*cache.Cache, error) {
				return cache.New(gredis.NewByteCache(w), cache.WithObserver(obs))
			}, gs.TagArg(name)).Name("redigo:" + name).Caller(1)
		}
		return nil
	})
}

// newClient is the gs entry: it dispatches to the injected Driver — the required
// pool-assembly Driver bean, which the container always supplies (the bundled
// DefaultDriver is registered unconditionally) — and the driver owns the full
// assembly. The Driver returns the Client complete: identity and governance are
// both applied while it is built, so nothing runs after this returns. See the
// Driver interface doc for the assembly contract and the two customization
// shapes.
//
// center is the runtime bean — the family's sole spokesperson: the
// resilience/fault/loadbalance authorities and the discovery directory are read
// from it rather than injected one by one — the ctor hands the center straight
// to the driver, which applies it in the constructor. The resilience manager is
// required — the container supplies it via the runtime — so a center
// without one fails at construction rather than degrading.
func newClient(ctx *gs.ContextProvider, name string, c Config, d Driver,
	runtime *governance.Runtime) (*gredis.Client, error) {

	// The pool's identity rides on a context derived here: every line below
	// carries it without repeating it. The provider's own context is left
	// alone — that one is the shared application context, not this
	// constructor's.
	cctx := log.WithFields(ctx.Context, log.String("addr", c.Addr))

	log.Debug(cctx, log.TagAppDef, "creating redigo client", func() []log.Field {
		return []log.Field{
			log.String("service_name", c.ServiceName),
		}
	})

	if err := errutil.RequireAny("redis",
		errutil.Field{Name: "addr", Value: c.Addr},
		errutil.Field{Name: "service-name", Value: c.ServiceName},
	); err != nil {
		return nil, err
	}

	// The driver reads c.Discovery (bound from the entry itself, with no
	// family-wide fallback) and resolves the backend, failing construction if
	// it names no bean.
	//
	// When in-process discovery owns the address, a configured addr can never
	// take effect — say so instead of dropping it silently. (In mesh mode the
	// sidecar owns discovery, so it is the service-name that is ignored; that
	// is the documented, shared-config case and stays quiet.)
	if runtime.UsesDiscovery(c.ServiceName) && c.Addr != "" {
		log.Warn(cctx, log.TagAppDef, "redigo: addr is ignored for an instance with a service-name: the address is resolved via service discovery",
			log.String("service_name", c.ServiceName))
	}

	// d owns pool assembly. It returns the wrapped Pool (NOT the raw
	// *redis.Pool): it may customize the wrapper itself, and downstream
	// consumers uniformly deal in the project's type. Governance rides the
	// runtime into the driver, so the pool is assembled complete — a
	// custom Driver's pool is governed too, without the Driver having to know
	// where the beans came from.
	w, err := d.CreateClient(ctx.Context, name, c, runtime)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "redigo create client failed")
		return nil, errutil.Explain(err, "failed to create redis client")
	}
	if w == nil {
		return nil, errutil.Explain(nil, "redis driver returned a nil pool")
	}

	// Fail fast (opt-in, e.g. ping=true): the redigo pool dials lazily, so when
	// Ping is set, probe the target once at startup. A misconfigured address or
	// unreachable server then surfaces during boot rather than on the first
	// request. The probe is the same single PING the Actuator indicator
	// runs (see [gredis.NewHealth]): it goes through the command chain but is
	// exempt from rate limit, breaker and fault like every health check, so a
	// tight startup budget cannot unbalance it.
	if c.Ping {
		if err := w.Probe(ctx.Context); err != nil {
			log.Error(cctx, log.TagAppDef, err, "redigo: startup ping failed")
			_ = w.Close() // stop resolver watch + close pool
			return nil, errutil.Explain(err, "redis: startup ping failed")
		}
	}

	log.Info(cctx, log.TagAppDef, "create redigo client success")
	return w, nil
}
