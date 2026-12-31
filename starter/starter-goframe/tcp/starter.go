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

// Package StarterGoFrameTCP registers goframe raw-TCP servers as Go-Spring
// starter beans. Each "${spring.goframe-tcp.<name>}" entry becomes one
// [ServerStarter] bean, named "goframe-tcp.<name>" and exported as a
// gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; the name has a default:
//
//	spring.goframe-tcp.api.addr=127.0.0.1:8003
//
// [Config] carries the listen address and the goframe server name. TLS and
// every other transport setting are native goframe code, set on
// [Instance.TCP] by the application's Server bean; the starter adds no keys
// for them.
//
// Every entry requires exactly one [Server] bean, named after the entry:
// spring.goframe-tcp.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — a *gtcp.Server on the configured
// address with no handler — and binds nothing; it is not registered as a
// bean. The application's Server bean calls it and binds its handler:
//
//	type apiServer struct{ handler *Handler }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.TCP.SetHandler(s.handler.serve)
//		return instance, nil
//	}
//
//	gs.Provide(func(handler *Handler) Server { return &apiServer{handler} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. The handler
// and per-server tuning live on the mutable [Instance.TCP]; a Server bean
// that wants a differently configured native server builds its own
// [Instance]. The lifecycle contract is the starter's: [ServerStarter.Run]
// starts after the ready signal, [ServerStarter.Stop] closes the listener.
// Do not add policy in the starter: framing, timeouts, keep-alives and error
// replies belong to the application's Server bean, which means them. Never
// branch on the name a Server bean is handed — a server with a different
// handler is another Server bean, named after its own entry.
//
// # Lifecycle
//
// An error from the [Server] bean fails at construction. gtcp.Server.Run is
// blocking and owns the accept loop, so [ServerStarter.Run] starts it in a
// goroutine after the readiness signal and reports a bind failure as a Run
// error. [ServerStarter.Stop] closes the listener, which ends the accept
// loop; Run then returns nil.
//
// # Limits worth knowing
//
//   - Shutdown closes the listener only. Established connections stay open
//     until the handler returns and closes its *gtcp.Conn, which the handler
//     owns.
//   - No service registration is built in. ghttp and grpcx snapshot gsvc's
//     registry when a server is constructed; gtcp does not, so the
//     application registers by hand and owns the two orderings the others
//     hide: bind before Register (poll the listen address once Run has
//     started, so a consumer never resolves a port that is not open yet) and
//     Deregister before Close (so a consumer never resolves an instance whose
//     listener is going away). Publish an explicit endpoint, because gtcp
//     does not detect a public IP the way ghttp's registration path does.
//     The pattern is to wrap ServerStarter in the application's own gs.Server
//     bean and do both around Run and Stop.
//   - No policy is built in. Framing, timeouts, keep-alives and error replies
//     belong to the application's Server bean.
package StarterGoFrameTCP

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
	starter.Component("goframe-tcp",
		starter.Kind("goframe-tcp"),
		starter.Claims("${spring.goframe-tcp}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix: one
	// process may run http, grpc, tcp and ws entries that share an entry
	// name.
	gs.Module(gs.OnProperty("spring.goframe-tcp"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.goframe-tcp}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("goframe-tcp." + name)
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
		log.Error(ctx, log.TagAppDef, err, "goframe-tcp create server failed")
		return nil, errutil.Explain(err, "goframe-tcp: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "goframe-tcp: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
