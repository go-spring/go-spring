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

// Package StarterSessionMemory wires [session.Memory] into Go-Spring under the
// shared "${spring.session}" prefix, so an application can be wired exactly like
// a production backend while running with zero external dependencies — local
// development, demos, and tests of session-consuming code.
//
// It is deliberately NOT for production multi-replica deployments: sessions live
// in one process and are not shared across replicas. Importing it is a statement
// that this deployment runs a single instance; for shared sessions blank-import
// starter-session-redis instead. Like every session backend it claims the
// "spring.session.<name>" entries declaring `backend=memory`; other backends may
// be imported alongside it.
package StarterSessionMemory

import (
	"context"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("session-memory",
		starter.Kind("session"),
		starter.Claims("${spring.session}", "memory"),
		starter.Config[Config](),
	)

	// Register one memory-backed store per instance whose `backend` names this
	// starter. conf.BindByBackend binds only the claimed entries, so another
	// backend's entry is never validated against this schema. The bean is named
	// by the instance alone, so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.session"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.session}", "memory")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(newStore, gs.ValueArg(c)).
				Name(name).
				As[session.SessionStore]().
				Destroy((*storeBean).Close)
		}
		return nil
	})
}

// storeBean is the named [session.SessionStore] bean plus the in-process
// backend it wraps. The concrete type is kept around for the destroy hook,
// which stops the sweeper.
type storeBean struct {
	session.SessionStore
	memory *session.Memory
}

// newStore is the bean constructor behind the instance name.
func newStore(c Config) (*storeBean, error) {
	m := session.NewMemory()
	// The sweeper belongs to the store and is released by the bean's destroy
	// hook, so its goroutine lives exactly as long as the bean does.
	m.StartCleanup(c.CleanInterval)
	return &storeBean{SessionStore: m, memory: m}, nil
}

// Close stops the background sweeper. It is the bean destructor.
func (b *storeBean) Close() error {
	b.memory.Stop()
	return nil
}
