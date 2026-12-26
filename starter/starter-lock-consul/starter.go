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

// Package StarterLockConsul integrates Consul as a distributed-lock backend
// for the [lock.Locker] abstraction in stdlib/lock.
//
// Blank-importing this starter registers one [lock.Locker] bean — named by the
// instance's own name — for every "spring.lock.<name>" entry whose
// `backend` is "consul", each backed by its own *api.Client. Because the bean
// type is the neutral [lock.Locker] interface and the name carries no backend,
// switching between Redis, etcd and Consul backends is a blank-import swap plus
// one config value change, with no application-code change — this is the
// Contributor archetype from starter/DESIGN.md §2.3.
// Leader election on top of any Locker is available via [lock.NewElection].
package StarterLockConsul

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/lock"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("lock-consul",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "consul"),
		starter.Config[Config](),
	)

	// Register one Locker bean per instance whose `backend` names this
	// implementation. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees — a foreign backend's incomplete block is never
	// validated against consul's schema. The bean is named by the instance
	// alone, so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.lock"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "consul")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newLocker, gs.IndexArg(1, gs.ValueArg(c))).
				Name(name).
				As[lock.Locker]().
				Destroy((*lockerBean).Close)

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false). It injects the bean registered above by
			// name and reuses the same shared connectivity probe as the startup
			// check.
			if c.Health {
				indicatorName := "lock-consul:" + name
				r.Provide(func(b *lockerBean) *health.Indicator {
					return &health.Indicator{
						Name:  indicatorName,
						Probe: b.consul.client.Probe,
					}
				}, gs.TagArg(name)).Name(indicatorName)
			}
		}
		return nil
	})
}

// lockerBean is the named Locker bean plus its consul backend. [lock.Locker]
// exposes no health surface, so the concrete type keeps the backend around for
// the indicator registered beside it.
type lockerBean struct {
	*lock.ObservedLocker
	consul *consulLocker
}

// newLocker is the bean constructor behind the instance name: it builds the
// consul locker and returns it as the concrete [lock.ObservedLocker] (trace
// span + duration metric + access log; lock.system="consul"). Observability is
// part of the locker's contract, not a switch — when starter-otel is not
// imported the global OTel providers are no-ops, so it adds negligible
// overhead. The locker is exported as lock.Locker by the registration's
// As[lock.Locker]().
func newLocker(ctx *gs.ContextProvider, c Config, obs lock.Observer) (*lockerBean, error) {
	inner, err := newConsulLocker(ctx, c)
	if err != nil {
		return nil, err
	}
	return &lockerBean{
		ObservedLocker: &lock.ObservedLocker{Locker: inner, System: "consul", Observer: obs},
		consul:         inner,
	}, nil
}
