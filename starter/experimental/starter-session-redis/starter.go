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

// Package StarterSessionRedis contributes Redis-backed
// [session.SessionStore] beans to a Go-Spring application. Blank-importing this
// package registers one Store per spring.session.<name>.backend=redis entry; each
// Store reuses the family *gredis.Client bean named by its `client` field
// (provided by a redis starter, starter-redigo, under
// spring.redis.<client>).
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it
// exports no port and holds no connection of its own, it merely contributes a
// bean type behind the framework-neutral session.SessionStore seam. Switching
// the session backend from Redis to any other distributed store is therefore a
// blank-import swap — no business code changes.
//
// The Store bean is named by the instance alone. session.SessionStore is a
// replaceable seam that more than one session backend contributes to, and the
// instances of all of them share the spring.session table: one name is one
// entry, so two backends can never register the same (name,
// session.SessionStore) pair. See starter/DESIGN.md §2.2.
//
// It is exported as session.SessionStore, so an application injects it by
// interface and hands it to a session.Manager to serve shared, cross-replica
// HTTP sessions. In its starter-http/server Server bean's Build, after
// assembling the standard *Instance:
//
//	mgr := session.NewManager(store, session.Options{})
//	s.HTTPServer.Handler = mgr.Middleware(s.ServeMux)
//
// with the store injected into the Server bean's constructor.
package StarterSessionRedis

import (
	"context"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("session-redis",
		starter.Kind("session"),
		starter.Claims("${spring.session}", "redis"),
		starter.Config[Config](),
	)
	// Register one store per instance whose `backend` names this starter.
	// conf.BindByBackend binds only the claimed entries, so another backend's
	// entry is never validated against this schema. The bean is named by the
	// instance alone, so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.session"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.session}", "redis")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			// Fail fast: silently defaulting to some arbitrary *gredis.Client
			// would hide a misconfiguration that only surfaces on the first
			// session read/write, potentially in production.
			if c.Client == "" {
				return errutil.Explain(nil, "session-redis: instance %q missing required property %q",
					name, "spring.session."+name+".client")
			}
			log.Debug(ctx, log.TagAppDef, "creating session store", func() []log.Field {
				return []log.Field{
					log.String("name", name),
					log.String("client", c.Client),
					log.String("key_prefix", c.KeyPrefix),
				}
			})
			// TagArg injects the *gredis.Client bean by name — this is the seam
			// that ties the store to a specific redis instance.
			r.Provide(newStore, gs.ValueArg(c), gs.TagArg(c.Client)).
				Name(name).
				As[session.SessionStore]()
		}
		return nil
	})
}
