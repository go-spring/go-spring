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

// Package StarterAnts provides an in-process goroutine pool backed by
// github.com/panjf2000/ants/v2. Blank-importing this package registers one
// *gopool.Pool bean per entry under the "spring.ants" prefix, each named after
// its entry and released on shutdown.
//
// [Config] is the per-entry block: sizing (size, pre-alloc, max-blocking-tasks,
// nonblocking) and worker expiry (expiry-duration, disable-purge). There is no
// address to configure, because the pool lives in this process. An entry's
// "driver" key names the [Driver] bean that assembles the pool; the bundled
// [DefaultDriver] is registered unconditionally, and
// "spring.ants.default-driver" is the family-level default for that key.
//
// The bean is the family's *gopool.Pool, not the raw *ants.Pool: Submit,
// SubmitValue, panic recovery and metrics are gopool's. A custom [Driver]
// chooses the backend behind it and nothing else. Metrics are exported through
// a [gopool.Observer] bean, replaced by providing another one.
package StarterAnts

import (
	"context"

	"go-spring.org/cloud/gopool"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("ants",
		starter.Kind("ants"),
		starter.Claims("${spring.ants}", ""),
		starter.Config[Config](),
	)

	// Default OTel Observer bean; an application that contributes its own
	// Observer takes precedence.
	gs.Provide(gopool.NewOTelObserver).Name("ants.observer").
		As[gopool.Observer]().As[gs.PreStopper]().
		Condition(gs.OnMissingBean[gopool.Observer]())

	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one pool per entry under ${spring.ants}. The prefix names the
	// implementation, so every entry is an instance and no `backend`
	// discriminator is needed; each entry's name becomes a named Pool bean.
	//
	// We use gs.Module so that the pool's bean name is
	// available to pass to the Driver.
	gs.Module(gs.OnProperty("spring.ants"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// `default-driver` is the one family-level key beside the entries: hidden
		// from the binder through this Storage view, it reaches the entries as
		// the `driver` tag's default.
		p = flatten.WithoutMapKeys(p, "spring.ants", []string{"default-driver"})
		return conf.BindEach(p, "${spring.ants}", func(name string, c Config) error {
			// IndexArg places name (index 1) and c (index 2) explicitly, and
			// index 0 (context.Context) gets the startup context via
			// gs.ContextArg(). Index 3 selects the
			// Driver bean by ${driver}: unset → the single Driver bean (an error
			// when more than one is registered — then name the one to use);
			// set → that bean name, and naming a bean that does not exist fails
			// loud. Index 4 injects the Observer bean ("?" allows disabling
			// metrics when nil is supplied explicitly).
			r.Provide(createPool, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
				gs.IndexArg(4, gs.TagArg("?")),
			).Name(name).Destroy(func(pool *gopool.Pool) error {
				// Release stops the purge goroutine and unregisters the
				// pool's stats observer; queued tasks are dropped.
				pool.Release()
				return nil
			})
			return nil
		})
	})
}

// createPool builds the pool through the supplied Driver — the required
// pool-assembly Driver bean, which the container always supplies (the bundled
// DefaultDriver is registered unconditionally) — which assembles the family's
// *gopool.Pool around its backend. The starter does not wrap the result.
func createPool(ctx context.Context, instanceName string, c Config, d Driver, obs gopool.Observer) (*gopool.Pool, error) {
	log.Debug(ctx, log.TagAppDef, "creating ants pool", func() []log.Field {
		return []log.Field{
			log.String("instance", instanceName),
			log.Int("size", c.Size),
		}
	})

	pool, err := d.CreatePool(ctx, instanceName, c, obs)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "ants: create pool failed",
			log.String("instance", instanceName),
			log.Int("size", c.Size))
		return nil, errutil.Explain(err, "ants: create pool %q", instanceName)
	}
	log.Info(ctx, log.TagAppDef, "init ants pool success",
		log.String("instance", instanceName),
		log.Int("size", c.Size))
	return pool, nil
}
