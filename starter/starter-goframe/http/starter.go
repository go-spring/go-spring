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

// Package StarterGoFrameHTTP registers goframe HTTP servers as Go-Spring
// starter beans. Each "${spring.goframe-http.<name>}" entry becomes one
// [ServerStarter] bean, named "goframe-http.<name>" and exported as a
// gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; the name defaults to
// "goframe-http.<entry>":
//
//	spring.goframe-http.api.addr=127.0.0.1:8000
//
// [Config] carries the listen address and the goframe server name. An unset
// name derives `goframe-http.<entry>` at binding, so entries need no name to
// stay distinct; an explicit name is used as written and must be unique among
// the goframe HTTP servers in the process, because goframe keeps its
// *ghttp.Server instances in one named registry and two servers sharing a
// name are the same server. TLS and every other transport setting are native
// goframe code, set on [Instance.HTTP] by the application's Server bean; the
// starter adds no keys for them.
//
// Every entry requires exactly one [Server] bean, named after the entry:
// spring.goframe-http.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — a *ghttp.Server named from Config
// on the configured address — and mounts no route; it is not registered as a
// bean. The application's Server bean calls it and adds what it owns:
//
//	type apiServer struct{ svc *Greeter }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.HTTP.BindHandler("/greet", s.greet)
//		return instance, nil
//	}
//
//	gs.Provide(func(svc *Greeter) Server { return &apiServer{svc} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Routes,
// middleware and per-server tuning live on the mutable [Instance.HTTP]; a
// Server bean that wants a differently configured native server builds its
// own [Instance]. The lifecycle contract is the starter's:
// [ServerStarter.Run] starts after the ready signal, [ServerStarter.Stop]
// shuts down. Do not add policy in the starter: recovery, CORS, auth, the
// response envelope and the like belong to the application's Server bean,
// which means them. Never branch on the name a Server bean is handed — a
// server with different routes is another Server bean, named after its own
// entry.
//
// # Lifecycle
//
// An error from the [Server] bean fails at construction. [ServerStarter.Run]
// binds its listener before the readiness signal (via ghttp's SetListener) so
// a port conflict is a Run error, then starts the server after the readiness
// signal. [ServerStarter.Stop] calls the native Shutdown, draining in-flight
// requests, and Run then returns nil.
//
// # Limits worth knowing
//
//   - name is a process-wide key shared with the ws sub-package: goframe
//     keeps every *ghttp.Server in one named registry, so two servers sharing
//     an explicit name are the same server. The starter-derived default
//     `goframe-http.<entry>` is unique per entry and does not collide with
//     ws defaults; an explicit collision is the user's configuration and is
//     not checked.
//   - No policy is built in. Recovery, CORS, auth, health and tracing
//     configuration belong to the application's Server bean, which means them.
//   - The response envelope is the application's. The starter wraps nothing;
//     ghttp.MiddlewareHandlerResponse is a choice the Server bean makes.
package StarterGoFrameHTTP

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
	starter.Component("goframe-http",
		starter.Kind("goframe-http"),
		starter.Claims("${spring.goframe-http}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix: one
	// process may run http, grpc, tcp and ws entries that share an entry
	// name.
	gs.Module(gs.OnProperty("spring.goframe-http"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.goframe-http}", func(name string, config Config) error {
			config.Name = serverName(name, config.Name)
			provider.Provide(newServer, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(config),
				gs.TagArg(name),
			).Name("goframe-http." + name)
			return nil
		})
	})
}

// serverName returns the configured goframe server name, deriving
// "goframe-http.<entry>" when the entry leaves it unset. The derived name is
// unique per entry and across the http and ws families, so entries without an
// explicit name never share one goframe *ghttp.Server.
func serverName(entry, configured string) string {
	if configured != "" {
		return configured
	}
	return "goframe-http." + entry
}

// newServer builds the entry's gs.Server through the [Server] bean named after
// the entry.
func newServer(ctx context.Context, name string, config Config, server Server,
	runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, name, config, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "goframe-http create server failed")
		return nil, errutil.Explain(err, "goframe-http: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "goframe-http: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
