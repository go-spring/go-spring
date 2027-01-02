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

// Package StarterGoFrameWS registers goframe WebSocket servers as Go-Spring
// starter beans. Each "${spring.goframe-ws.<name>}" entry becomes one
// [ServerStarter] bean, named "goframe-ws.<name>" and exported as a gs.Server.
// The underlying server is the same *ghttp.Server the http sub-package uses;
// only the key family and the bean namespace differ.
//
// # Configuration
//
// Each entry supplies the listen address; the name defaults to
// "goframe-ws.<entry>":
//
//	spring.goframe-ws.api.addr=127.0.0.1:8002
//
// [Config] carries the listen address and the goframe server name. An unset
// name derives `goframe-ws.<entry>` at binding, so entries need no name to
// stay distinct (and never collide with http defaults); an explicit name is
// used as written and must be unique among the goframe HTTP servers in the
// process, because goframe keeps its *ghttp.Server instances in one named
// registry shared with the http sub-package. TLS and every other transport
// setting are native goframe code, set on [Instance.WS] by the application's
// Server bean; the starter adds no keys for them.
//
// Every entry requires exactly one [Server] bean, named after the entry:
// spring.goframe-ws.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — a *ghttp.Server named from Config
// on the configured address — and mounts no WebSocket route; it is not
// registered as a bean. The application's Server bean calls it and adds what
// it owns:
//
//	type apiServer struct{ hub *Hub }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.WS.BindHandler("/ws", s.hub.handle)
//		return instance, nil
//	}
//
//	gs.Provide(func(hub *Hub) Server { return &apiServer{hub} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. WebSocket
// routes, middleware and per-server tuning live on the mutable [Instance.WS];
// a Server bean that wants a differently configured native server builds its
// own [Instance]. The lifecycle contract is the starter's:
// [ServerStarter.Run] starts after the ready signal, [ServerStarter.Stop]
// shuts down. Do not add policy in the starter: upgrade rules, origin checks,
// heartbeats and the like belong to the application's Server bean, which
// means them. Never branch on the name a Server bean is handed — a server
// with different routes is another Server bean, named after its own entry.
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
//   - name is shared with the http sub-package. Both build *ghttp.Server, so
//     a ws entry and an http entry with the same explicit name are the same
//     server. The starter-derived default `goframe-ws.<entry>` is unique per
//     entry and does not collide with http defaults; an explicit collision
//     is the user's configuration and is not checked.
//   - Service registration rides on ghttp. The ws server is a *ghttp.Server,
//     so gsvc.SetRegistry before construction registers it like any HTTP
//     server (see http/examples/naming-etcd); a client resolves the name with
//     the registry's Search and dials the endpoint itself, because gclient's
//     discovery middleware is HTTP-only.
//   - No policy is built in. Upgrade rules, origin checks, heartbeats and
//     framing belong to the application's Server bean.
package StarterGoFrameWS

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
	starter.Component("goframe-ws",
		starter.Kind("goframe-ws"),
		starter.Claims("${spring.goframe-ws}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix: one
	// process may run http, grpc, tcp and ws entries that share an entry
	// name.
	gs.Module(gs.OnProperty("spring.goframe-ws"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.goframe-ws}", func(name string, config Config) error {
			config.Name = serverName(name, config.Name)
			provider.Provide(newServer, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(config),
				gs.TagArg(name),
			).Name("goframe-ws." + name)
			return nil
		})
	})
}

// serverName returns the configured goframe server name, deriving
// "goframe-ws.<entry>" when the entry leaves it unset. The derived name is
// unique per entry and across the http and ws families, so entries without an
// explicit name never share one goframe *ghttp.Server.
func serverName(entry, configured string) string {
	if configured != "" {
		return configured
	}
	return "goframe-ws." + entry
}

// newServer builds the entry's gs.Server through the [Server] bean named after
// the entry.
func newServer(ctx context.Context, name string, config Config, server Server,
	runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, name, config, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "goframe-ws create server failed")
		return nil, errutil.Explain(err, "goframe-ws: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "goframe-ws: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
