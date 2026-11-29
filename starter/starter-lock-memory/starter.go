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
// production backend (config keys, bean injection, observe wrapping) while
// running with zero external dependencies — local development, demos, and
// tests of lock-consuming code.
//
// It is deliberately NOT for production multi-replica coordination: the lock's
// scope is one process. Importing it is a statement that this deployment runs
// a single instance; for real coordination blank-import a backed starter
// (starter-lock-redis / -etcd / -consul / -k8s) instead. Like every lock
// backend it claims the "spring.lock.<name>" entries declaring
// `backend=memory`; other backends may be imported alongside it.
package StarterLockMemory

import (
	"go-spring.org/cloud/lock"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Register one memory-backed Locker per instance whose `backend` names this
	// starter. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. The bean is named by the instance alone,
	// so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.lock"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "memory")
		if err != nil {
			return err
		}
		for name, one := range claimed {
			r.Provide(newLocker, gs.ValueArg(one)).
				Name(name).
				Destroy(destroyLocker).
				Caller(1)
		}
		return nil
	})
}

// destroyLocker closes the Locker (passes through the observe wrapper).
func destroyLocker(l lock.Locker) error {
	return l.Close()
}

// newLocker builds one MemoryLocker-backed Locker and wraps it with the shared
// observe adapter. Observability is part of the locker's contract, not a
// switch. Timing knobs (TTL, renew, retry) are not configured here — they are
// per-acquire [lock.Option] values, identical across every backend.
func newLocker(c Config, obs lock.Observer) (lock.Locker, error) {
	return lock.ObserveWith(lock.NewMemoryLocker(), "memory", obs), nil
}
