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

// Package StarterKratosGRPC runs kratos gRPC servers as Go-Spring starter
// beans, following kratos' own model: one native transport server and one
// kratos.App per configured entry. Each "${spring.kratos-grpc.<name>}" entry
// becomes one [ServerStarter] bean, exported as a gs.Server named
// "kratos-grpc.<name>".
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.kratos-grpc.api.addr=127.0.0.1:9000
//
// [Config] carries the endpoint and identity: the listen address, the kratos
// app name, the listen network and the transport's per-request timeout, plus
// the shared tls block (spring.kratos-grpc.<name>.tls.*), off by default;
// enabled, [NewInstance] builds the server certificate pair from cert-file and
// key-file and hands it to kgrpc.TLSConfig. Kratos has no runtime config-file
// format, so its native configuration beyond these is expressed as code, not
// as Go-Spring keys.
//
// Every entry requires exactly one [Server] bean, named after the entry:
// spring.kratos-grpc.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — the native transport server and the
// kratos.App carrying the service name — and registers no service; it is not
// registered as a bean. The application's Server bean calls it and registers
// its services on what comes back:
//
//	type apiServer struct{ svc *Greeter }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		pb.RegisterGreeterServer(instance.GRPC, s.svc)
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
// [Server] is the one code seam, and it owns the full assembly. Services and
// middleware go on the native transport server [Instance.GRPC]; middleware is
// installed with its Use, not as an app option. Native kratos.Option values
// for the kratos.App — a registry (kratos.Registrar), metadata, start/stop
// hooks — exist only when the app is built, so a Server bean that needs them
// calls [NewInstance] with them, then registers on the result. A Server bean
// that wants a different transport server builds it with the native package
// and returns its own [Instance]. The lifecycle contract is the starter's:
// [ServerStarter.Run] starts the app after the ready signal, [ServerStarter.Stop]
// tears it down. Do not add policy in the starter: recovery, tracing, metrics,
// the kratos log bridge and the like belong to the application's Server bean,
// which means them. Never branch on the name a Server bean is handed — a
// server with different services is another Server bean, named after its own
// entry.
//
// # Lifecycle
//
// An error from the [Server] bean fails at construction. [ServerStarter.Run]
// starts app.Run after the readiness signal; kratos binds the listener there,
// so a port conflict surfaces at Run. [ServerStarter.Stop] signals Run, which
// tears the App down with app.Stop.
//
// # Limits worth knowing
//
//   - The transport is bare. Recovery, tracing, metrics, request logging, the
//     kratos log bridge and governance are not installed; the application adds
//     them, which means owning their policy. Kratos' gRPC server does register
//     the standard grpc.health.v1.Health service itself.
//   - TLS is the shared tls block and nothing more. Go-Spring does not expose
//     kratos' native transport options as keys; a Server bean that needs one
//     builds the transport with kgrpc.NewServer itself.
//   - A port conflict is found at Run, not at construction. The address is not
//     probed before the kratos.App starts.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
package StarterKratosGRPC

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
	starter.Component("kratos-grpc",
		starter.Kind("kratos-grpc"),
		starter.Claims("${spring.kratos-grpc}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name.
	gs.Module(gs.OnProperty("spring.kratos-grpc"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.kratos-grpc}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("kratos-grpc." + name)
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
		log.Error(ctx, log.TagAppDef, err, "kratos-grpc create server failed")
		return nil, errutil.Explain(err, "kratos-grpc: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "kratos-grpc: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
