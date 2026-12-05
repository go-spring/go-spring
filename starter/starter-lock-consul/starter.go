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
	gs.Module(gs.OnProperty("spring.lock"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "consul")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newLocker, gs.IndexArg(1, gs.ValueArg(c))).
				Name(name).
				Destroy(destroyLocker).
				Caller(1)
		}
		return nil
	})
}

// destroyLocker is the per-bean destructor. The api.Client itself has no
// Close, so Close on the locker only guards the sync.Once contract; the actual
// cleanup work lives in each Lock handle's Unlock. The bean is a lock.Locker
// (possibly observe-wrapped); Close passes through the wrapper.
func destroyLocker(l lock.Locker) error {
	return l.Close()
}

// newLocker is the bean constructor behind the instance name: it builds the
// consul locker and wraps it with the shared observe-lock adapter (trace span +
// duration metric + access log; lock.system="consul"). Observability is part of
// the locker's contract, not a switch — when starter-otel is not imported the
// global OTel providers are no-ops, so the wrapper adds negligible overhead.
func newLocker(ctx *gs.ContextProvider, c Config, obs lock.Observer) (lock.Locker, error) {
	inner, err := newConsulLocker(ctx, c)
	if err != nil {
		return nil, err
	}
	return lock.ObserveWith(inner, "consul", obs), nil
}
