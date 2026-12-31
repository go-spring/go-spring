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

// Package StarterEcho registers Echo servers as Go-Spring starter beans. Each
// "${spring.echo.<name>}" entry becomes one [ServerStarter] bean, named after
// the entry and exported as a gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.echo.api.addr=127.0.0.1:8000
//
// [Config] carries the listener settings — read, write and idle timeouts and
// the server-side TLS block.
//
// Every entry requires exactly one [Server] bean, named after the
// entry: spring.echo.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — a bare engine, an
// http.Server configured from Config and TLS — and mounts no route; it is not
// registered as a bean. The application's Server bean calls it and mounts its
// routes and middleware on what comes back:
//
//	type apiServer struct{ repo *Repo }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.Echo.GET("/greet", func(c echo.Context) error { return c.String(200, repo.Greet()) })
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
// [Instance.Echo]; a Server bean that wants a different engine, a different
// http.Server or a wrapped listener builds its own [Instance]. The lifecycle
// contract is the starter's: [ServerStarter.Run] binds before the ready
// signal, [ServerStarter.Stop] drains. Do not add policy in the starter:
// recovery, tracing, request IDs, CORS and the like belong to the
// application's Server bean, which means them. Never branch on the name a
// Server bean is handed — a server with different routes is another Server
// bean, named after its own entry.
//
// # Lifecycle
//
// A misconfigured TLS block or an error from the [Server] bean fails at
// construction. [ServerStarter.Run] binds the listener immediately — a port
// conflict fails at startup — and serves after the readiness signal.
// [ServerStarter.Stop] drains in-flight requests through http.Server.Shutdown.
//
// # Limits worth knowing
//
//   - The engine is bare: echo.New() is the bare engine, so nothing is logged
//     or recovered unless the application mounts it. Recovery, request
//     logging, CORS, compression and the like are the application's
//     Server bean's.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
//   - ca-file means mTLS: when set, the server requires and verifies client
//     certificates.
//   - Timeouts have no per-route override. They are server-wide, because they
//     are properties of the listener the standard assembly owns.
package StarterEcho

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
	starter.Component("echo",
		starter.Kind("echo"),
		starter.Claims("${spring.echo}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix, since a
	// process runs many server families and the bare entry name would
	// collide across them.
	gs.Module(gs.OnProperty("spring.echo"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.echo}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("echo." + name)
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
		log.Error(ctx, log.TagAppDef, err, "echo create server failed")
		return nil, errutil.Explain(err, "echo: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "echo: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
