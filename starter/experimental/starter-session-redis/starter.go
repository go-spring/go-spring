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
// package registers one Store per entry under spring.session.redis.<name>; each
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
// The Store bean is named "<impl>.<name>" — here "redis.<name>", the config
// instance's name qualified by this backend — because session.SessionStore is a
// replaceable seam that more than one session backend can contribute. A bare
// instance name would let this backend and a second one register the same
// (name, session.SessionStore) pair and fail the container's start-up
// duplicate check. See starter/DESIGN.md §2.2.
//
// It is exported as session.SessionStore, so an application injects it by
// interface and hands it to a session.Manager to serve shared, cross-replica
// HTTP sessions:
//
//	gs.Provide(func(store session.SessionStore) *gs.HttpServeMux {
//	    mgr := session.NewManager(store, session.Options{})
//	    return &gs.HttpServeMux{Handler: mgr.Middleware(mux)}
//	}, gs.TagArg("web"))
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
		starter.Claims("${spring.session.redis}", ""),
		starter.Config[Config](),
	)
	// The prefix names the implementation, so no `backend` discriminator is
	// needed: every entry under the prefix is an instance.
	gs.Module(gs.OnProperty("spring.session.redis"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.session.redis}", func(name string, c Config) error {
			// Fail fast: silently defaulting to some arbitrary *gredis.Client
			// would hide a misconfiguration that only surfaces on the first
			// session read/write, potentially in production.
			if c.Client == "" {
				return errutil.Explain(nil, "session-redis: instance %q missing required property %q",
					name, "spring.session.redis."+name+".client")
			}
			log.Debug(context.Background(), log.TagAppDef, "creating session store", func() []log.Field {
				return []log.Field{
					log.String("name", name),
					log.String("client", c.Client),
					log.String("key_prefix", c.KeyPrefix),
				}
			})
			// TagArg injects the *gredis.Client bean by name — this is the seam
			// that ties the store to a specific redis instance.
			r.Provide(newStore, gs.ValueArg(c), gs.TagArg(c.Client)).
				Name(beanQualifier + "." + name).
				Export(gs.As[session.SessionStore]()).
				Caller(1)
			return nil
		})
	})
}

// beanQualifier names this backend inside the session.SessionStore seam: a
// store's bean is "<beanQualifier>.<config name>", matching the gorm and
// registry families' <impl>.<name> shape (starter/DESIGN.md §2.2).
const beanQualifier = "redis"
