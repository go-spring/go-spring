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

package StarterAnts

import (
	"context"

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
	gs.Provide(NewOTelObserver).Condition(gs.OnMissingBean[Observer]()).Caller(1)

	// Register one pool per entry under ${spring.ants}. The prefix names the
	// implementation, so every entry is an instance and no `backend`
	// discriminator is needed; each entry's name becomes a named Pool bean.
	//
	// We use gs.Module instead of gs.Group so that the pool's bean name is
	// available to pass to PoolObserver and Observer, and to attach Caller(1).
	gs.Module(gs.OnProperty("spring.ants"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.ants}", func(name string, c Config) error {
			// Index 1 selects the Driver bean by ${driver} ("?" → nullable
			// by-type, falling back to DefaultDriver when absent; an explicit
			// missing name fails startup).
			// Index 2 collects every PoolObserver bean ("?" allows empty).
			// Index 3 injects the Observer bean ("?" allows disabling metrics
			// when nil is supplied explicitly).
			r.Provide(func(ctx *gs.ContextProvider, d Driver, observers []PoolObserver, obs Observer) (Pool, error) {
				return createPool(ctx.Context, name, c, d, observers, obs)
			},
				gs.IndexArg(1, gs.TagArg(c.Driver)),
				gs.IndexArg(2, gs.TagArg("?")),
				gs.IndexArg(3, gs.TagArg("?")),
			).Name(name).Destroy(func(pool Pool) error {
				return destroyPool(pool, c)
			}).Caller(1)
			return nil
		})
	})
}

// createPool builds the pool through the supplied Driver (falling back to the
// bundled DefaultDriver when d is nil) and wraps it with the folded
// PoolObserver chain and Observer metrics hooks.
func createPool(ctx context.Context, instanceName string, c Config, d Driver, observers []PoolObserver, obs Observer) (Pool, error) {
	cctx := log.WithFields(ctx,
		log.String("instance", instanceName),
		log.Int("size", c.Size))

	log.Debug(cctx, log.TagAppDef, "creating ants pool", nil)

	if d == nil {
		d = DefaultDriver{}
	}
	pool, err := d.CreatePool(c)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "ants: create pool failed")
		return nil, errutil.Explain(err, "ants: create pool %q", instanceName)
	}
	log.Info(cctx, log.TagAppDef, "init ants pool success")
	return newObservedPool(pool, instanceName, observers, obs), nil
}

// destroyPool releases the pool, stopping its background purge goroutine and
// unregistering its stats observer. When ReleaseTimeout > 0, it waits up to
// that duration for in-flight workers to finish.
func destroyPool(pool Pool, c Config) error {
	if c.ReleaseTimeout > 0 {
		if rp, ok := pool.(releaseTimeoutPool); ok {
			return rp.ReleaseTimeout(c.ReleaseTimeout)
		}
	}
	pool.Release()
	return nil
}
