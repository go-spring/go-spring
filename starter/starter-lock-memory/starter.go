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

// Package StarterLockMemory wires [lock.MemoryLocker] into Go-Spring under the
// shared "${spring.lock}" prefix, so an application can be wired exactly like a
// production backend (config keys, bean injection, observe wrapping, startup
// probe and health indicator) while running with zero external dependencies —
// local development, demos, and tests of lock-consuming code.
//
// It is deliberately NOT for production multi-replica coordination: the lock's
// scope is one process. Importing it is a statement that this deployment runs
// a single instance; for real coordination blank-import a backed starter
// (starter-lock-redis / -etcd / -consul / -k8s) instead. Like every lock
// backend it claims the "spring.lock.<name>" entries declaring
// `backend=memory`; other backends may be imported alongside it.
package StarterLockMemory

import (
	"context"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/lock"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

// probeKey is the lock the startup probe and the health indicator take and
// release. It lives in the same key space as the application's locks, so an
// application that holds this exact key sees the instance reported DOWN.
const probeKey = "gs:lock:probe"

func init() {
	// Component declares what this starter contributes.
	starter.Component("lock-memory",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "memory"),
		starter.Config[Config](),
	)

	// Register one memory-backed Locker per instance whose `backend` names this
	// starter. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. The bean is named by the instance alone,
	// so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.lock"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "memory")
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
			// name and runs the same acquire as the startup probe.
			if one.Health {
				indicatorName := "lock-memory:" + name
				r.Provide(func(b *lockerBean) *health.Indicator {
					return &health.Indicator{
						Name:  indicatorName,
						Probe: b.memory.Probe,
					}
				}, gs.TagArg(name)).Name(indicatorName)
			}
		}
		return nil
	})
}

// memoryLocker is the in-process locker plus the probe the health indicator
// and the startup check share. [lock.Locker] exposes no health surface.
type memoryLocker struct {
	*lock.MemoryLocker
}

// Probe takes and releases the probe lock: nil means the locker is ready to
// hand out locks. It honors the ctx it is given and leaves no hold behind.
func (l *memoryLocker) Probe(ctx context.Context) error {
	held, ok, err := l.TryAcquire(ctx, probeKey, lock.WithRenewInterval(-time.Nanosecond))
	if err != nil {
		return errutil.Explain(err, "lock-memory: probe failed")
	}
	if !ok {
		return errutil.Explain(nil, "lock-memory: probe lock %q is held", probeKey)
	}
	return held.Unlock(ctx)
}

// lockerBean is the named Locker bean plus its in-process backend. The
// concrete type is kept around for the indicator registered beside it.
type lockerBean struct {
	*lock.ObservedLocker
	memory *memoryLocker
}

// newLocker is the bean constructor behind the instance name: it builds the
// memory locker and returns it as the concrete [lock.ObservedLocker] (trace
// span + duration metric + access log; lock.system="memory"). Observability is
// part of the locker's contract, not a switch — when starter-otel is not
// imported the global OTel providers are no-ops, so it adds negligible
// overhead. The locker is exported as lock.Locker by the registration's
// As[lock.Locker]().
func newLocker(ctx context.Context, c Config, obs lock.Observer) (*lockerBean, error) {
	inner := &memoryLocker{MemoryLocker: lock.NewMemoryLocker()}
	if c.Ping {
		pctx, cancel := context.WithTimeout(ctx, c.PingTimeout)
		defer cancel()
		if err := inner.Probe(pctx); err != nil {
			return nil, err
		}
	}
	return &lockerBean{
		ObservedLocker: &lock.ObservedLocker{Locker: inner, System: "memory", Observer: obs},
		memory:         inner,
	}, nil
}
