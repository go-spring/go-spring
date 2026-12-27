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

// Package StarterLockEtcd wires an etcd-backed distributed lock into
// Go-Spring. Blank-importing the package registers one [lock.Locker] bean per
// entry under "${spring.lock}", each owning its own StarterEtcd.Client. Every
// acquired lock runs on a fresh concurrency.Session so its lease and Lost()
// channel are independent from other holds.
//
// This starter is the Contributor archetype for the lock abstraction: switching
// the backend to Redis or Consul is a blank-import swap in the application's
// main package. Business code depends only on the lock.Locker interface and
// never on this package.
package StarterLockEtcd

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
	starter.Component("lock-etcd",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "etcd"),
		starter.Config[Config](),
	)

	// Register one etcd-backed Locker per instance whose `backend` names this
	// starter. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. The bean is named by the instance alone,
	// so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.lock"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "etcd")
		if err != nil {
			return err
		}
		for name, one := range claimed {
			r.Provide(newLocker, gs.IndexArg(0, gs.ContextArg()), gs.IndexArg(1, gs.ValueArg(one))).
				Name(name).
				As[lock.Locker]().
				Destroy((*lockerBean).Close)

			// Contribute a health indicator for this instance unless the user
			// disabled it (health=false). It injects the bean registered above by
			// name and runs the same Status check as the startup probe.
			if one.Health {
				indicatorName := "lock-etcd:" + name
				r.Provide(func(b *lockerBean) *health.Indicator {
					return &health.Indicator{
						Name: indicatorName,
						Probe: func(ctx context.Context) error {
							return b.etcd.client.Probe(ctx)
						},
					}
				}, gs.TagArg(name)).Name(indicatorName)
			}
		}
		return nil
	})
}

// lockerBean is the named Locker bean plus its etcd backend. [lock.Locker]
// exposes no health surface, so the concrete type keeps the backend around for
// the indicator registered beside it.
type lockerBean struct {
	*lock.ObservedLocker
	etcd *etcdLocker
}

// newLocker is the bean constructor behind the instance name: it builds the
// etcd locker and returns it as the concrete [lock.ObservedLocker] (trace
// span + duration metric + access log; lock.system="etcd"). Observability is
// part of the locker's contract, not a switch — when starter-otel is not
// imported the global OTel providers are no-ops, so it adds negligible
// overhead. The locker is exported as lock.Locker by the registration's
// As[lock.Locker]().
func newLocker(ctx context.Context, c Config, obs lock.Observer) (*lockerBean, error) {
	inner, err := newEtcdLocker(ctx, c)
	if err != nil {
		return nil, err
	}
	return &lockerBean{
		ObservedLocker: &lock.ObservedLocker{Locker: inner, System: "etcd", Observer: obs},
		etcd:           inner,
	}, nil
}
