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

// Package StarterLockRedis contributes Redis-backed [lock.Locker] beans to a
// Go-Spring application. Blank-importing this package registers one Locker —
// named by the instance's own name — for every spring.lock.<name>
// entry whose `backend` is `redis`; each Locker reuses the family
// *gredis.Client bean named by its `client` field (provided by a redis starter,
// starter-redigo, under spring.redis.<client>).
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it
// exports no port and holds no connection of its own, it merely contributes
// a bean type behind the framework-neutral lock.Locker seam. Switching the
// lock backend from Redis to etcd/consul is therefore a blank-import swap —
// no business code changes.
//
// The Locker bean is registered under its config name and exported as
// lock.Locker, so callers inject it by interface. The bean is wrapped with the
// observe-lock adapter by default (trace span + metric + access log); set
//
//	type Service struct {
//	    Lock lock.Locker `autowire:"jobs"`
//	}
//
// Leader election is available for free via lock.NewElection over the same
// Locker (see [go-spring.org/spring/lock.Election]).
package StarterLockRedis

import (
	"go-spring.org/cloud/lock"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes. The gs-schema generator
	// reads it statically and cross-checks it against the conf.BindByBackend call
	// in starter.go; the actuator reads it at runtime through starter.Descriptors.
	starter.Component("lock-redis",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "redis"),
		starter.Config[Config](),
	)
	// Register one redis-backed Locker per instance whose `backend` names this
	// starter. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. The bean is named by the instance alone,
	// so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.lock"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "redis")
		if err != nil {
			return err
		}
		for name, one := range claimed {
			// IndexArg is required because index 0 is *gs.ContextProvider;
			// a bare ValueArg would bind to index 0 instead.
			r.Provide(newLocker,
				gs.IndexArg(1, gs.ValueArg(one)),
				gs.IndexArg(2, gs.TagArg(one.Client)),
			).
				Name(name).
				Destroy(destroyLocker).
				Caller(1)
		}
		return nil
	})
}

// destroyLocker stops background renew goroutines. It never touches the
// injected *gredis.Client — the redis starter owns that lifecycle. The bean is a
// lock.Locker (possibly observe-wrapped); Close passes through the wrapper.
func destroyLocker(l lock.Locker) error {
	return l.Close()
}

// newLocker is the bean constructor behind the instance name: it builds the
// redis locker and wraps it with the shared observe-lock adapter (trace span +
// duration metric + access log; lock.system="redis"). Observability is part of
// the locker's contract, not a switch — when starter-otel is not imported the
// global OTel providers are no-ops, so the wrapper adds negligible overhead.
func newLocker(ctx *gs.ContextProvider, c Config, client *gredis.Client, obs lock.Observer) (lock.Locker, error) {
	inner, err := newRedisLocker(ctx, c, client)
	if err != nil {
		return nil, err
	}
	return lock.ObserveWith(inner, "redis", obs), nil
}
