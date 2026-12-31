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

// Package StarterHTTPServer registers net/http servers as Go-Spring starter
// beans. Each "${spring.http.<name>}" entry becomes one [ServerStarter] bean,
// named after the entry and exported as a gs.Server. The package also
// supplies the security middleware family for those servers: bearer
// authentication, authority checks and the browser-facing CORS/CSRF filters,
// expressed as ordinary net/http decorators. The identity model lives in
// go-spring.org/cloud/security and is shared by every server family.
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.http.api.addr=127.0.0.1:8000
//
// [Config] carries the listener settings — read, write and idle timeouts and
// the server-side TLS block.
//
// Every entry requires exactly one [Server] bean, named after the
// entry: spring.http.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — an empty ServeMux, an
// http.Server configured from Config and TLS — and registers no route; it is
// not registered as a bean. The application's Server bean calls it and
// registers its routes and middleware on what comes back:
//
//	type apiServer struct{ v security.TokenValidator }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.ServeMux.Handle("/api/me", Chain(Authenticate(s.v, true))(http.HandlerFunc(me)))
//		return instance, nil
//	}
//
//	gs.Provide(func(v security.TokenValidator) Server { return &apiServer{v} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Routes live
// on the mutable [Instance.ServeMux] and middleware wraps the handler the
// http.Server serves, [Instance.HTTPServer].Handler; a Server bean that wants
// a different mux, a different http.Server or a wrapped listener builds its
// own [Instance]. The lifecycle contract is the starter's: [ServerStarter.Run]
// binds before the ready signal, [ServerStarter.Stop] drains. Do not add
// policy in the starter: recovery, tracing, request IDs, CORS and the like
// belong to the application's Server bean, which means them, and this
// package's [Chain], [Authenticate], [Authorize], [CORS], [CSRF] and
// [ServerPolicy] are what it composes there. Never branch on the name a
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
//   - The mux is empty: http.NewServeMux() registers nothing, so every route
//     and every middleware is the application's Server bean's.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
//   - ca-file means mTLS: when set, the server requires and verifies client
//     certificates.
//   - Timeouts have no per-route override. They are server-wide, because they
//     are properties of the listener the standard assembly owns.
package StarterHTTPServer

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
	starter.Component("http-server",
		starter.Kind("http"),
		starter.Claims("${spring.http}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix, since a
	// process runs many server families and the bare entry name would
	// collide across them.
	gs.Module(gs.OnProperty("spring.http"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.http}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("http." + name)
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
		log.Error(ctx, log.TagAppDef, err, "http create server failed")
		return nil, errutil.Explain(err, "http: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "http: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
