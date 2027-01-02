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

// Package StarterHertz registers Hertz servers as Go-Spring starter beans. Each
// "${spring.hertz.<name>}" entry becomes one [ServerStarter] bean named
// "hertz.<name>" and exported as a gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.hertz.api.addr=127.0.0.1:8000
//
// [Config] carries the listener settings — read, write and idle timeouts and
// the server-side TLS block.
//
// Every entry requires exactly one [Server] bean, named after the
// entry: spring.hertz.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — an engine configured from Config
// (address, timeouts, TLS) — and mounts no route; it is not registered as a
// bean. The application's Server bean calls it and mounts its routes and
// middleware on what comes back:
//
//	type apiServer struct{ repo *Repo }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.Hertz.GET("/greet", func(_ context.Context, c *app.RequestContext) error { return c.String(200, repo.Greet()) })
//		return instance, nil
//	}
//
//	gs.Provide(func(repo *Repo) Server { return &apiServer{repo} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Routes,
// middleware and per-engine tuning live on the mutable engine
// [Instance.Hertz]; a Server bean that wants its own engine options builds its
// own [Instance] with the `config.Option`s it chooses. The lifecycle contract
// is the starter's: [ServerStarter.Run] serves only after the ready signal,
// [ServerStarter.Stop] drains. Do not add policy in the starter: recovery,
// tracing, request IDs, CORS and the like belong to the application's Server
// bean, which means them. Never branch on the name a Server bean is handed — a
// server with different routes is another Server bean, named after its own
// entry.
//
// # Lifecycle
//
// A misconfigured TLS block or an error from the [Server] bean fails at
// construction. [ServerStarter.Run] serves only after the readiness signal, and
// the engine binds its port there, not at construction; an address the engine
// cannot listen on is reported after the readiness signal: with the default
// netpoll transport the engine panics out of Run (recovered into a failed
// startup), with the standard transport Run returns the error.
// [ServerStarter.Stop] drains in-flight requests through the engine's Shutdown.
//
// # Limits worth knowing
//
//   - The engine is bare: server.New() installs no middleware, so nothing is
//     logged or recovered unless the application mounts it. Recovery, request
//     logging, CORS, compression and the like are the application's Server
//     bean's.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
//   - ca-file means mTLS: when set, the server requires and verifies client
//     certificates.
//   - Timeouts have no per-route override. They are engine-wide construction
//     options of the engine the standard assembly builds.
package StarterHertz

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	starter.Component("hertz",
		starter.Kind("hertz"),
		starter.Claims("${spring.hertz}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix, since a
	// process runs many server families and the bare entry name would
	// collide across them.
	gs.Module(gs.OnProperty("spring.hertz"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.hertz}", func(name string, config Config) error {
			provider.Provide(newServer, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(config),
				gs.TagArg(name),
			).Name("hertz." + name)
			return nil
		})
	})
}

// newServer builds the entry's gs.Server through the [Server] bean named after
// the entry.
func newServer(ctx context.Context, name string, config Config, server Server,
	runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, name, config, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "hertz create server failed")
		return nil, errutil.Explain(err, "hertz: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "hertz: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
