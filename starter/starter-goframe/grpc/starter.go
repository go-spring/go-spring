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

// Package StarterGoFrameGRPC registers goframe gRPC servers as Go-Spring
// starter beans. Each "${spring.goframe-grpc.<name>}" entry becomes one
// [ServerStarter] bean, named "goframe-grpc.<name>" and exported as a
// gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; the name has a default:
//
//	spring.goframe-grpc.api.addr=127.0.0.1:8001
//
// [Config] carries the listen address and the goframe service name, which is
// reported to goframe and, when a registry is installed, to that registry.
// TLS credentials, interceptors and every other native setting are
// grpc.ServerOptions the application's Server bean hands to [NewInstance];
// the starter adds no keys for them.
//
// Every entry requires exactly one [Server] bean, named after the entry:
// spring.goframe-grpc.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — a *grpcx.GrpcServer from Config
// with no service registered — and is not registered as a bean. The
// application's Server bean calls it, registers its services on
// [Instance.GRPC] and adds what else the application owns:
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
// [Server] is the one code seam, and it owns the full assembly. Native
// grpc.ServerOptions (TLS credentials, interceptors, message limits) go into
// [NewInstance] as its variadic options, appended after the ones
// [Config.GrpcServerConfig] derives, and the services go onto [Instance.GRPC].
// The lifecycle runs the grpcx server that NewInstance builds, so a Server
// bean always starts from NewInstance and adds its options to the call. The
// lifecycle contract is the starter's: [ServerStarter.Run] starts after the
// ready signal, [ServerStarter.Stop] stops. Do not add policy in the starter:
// recovery, access logs, health and business interceptors belong to the
// application's Server bean, which means them. Never branch on the name a
// Server bean is handed — a server with different services is another Server
// bean, named after its own entry.
//
// # Lifecycle
//
// NewInstance has no error path, and Run returns no serve error: grpcx
// reports failures through its own logger, which exits the process. An
// address without a port exits from grpcx.Server.New during construction;
// a bind or service-registration failure exits from Start (Run's own call).
// [ServerStarter.Run] calls grpcx's non-blocking Start after the readiness
// signal, and [ServerStarter.Stop] calls the native grpcx Stop (a
// GracefulStop); Run then returns nil. grpcx also installs its own gproc
// shutdown handler, and Go-Spring still decides when shutdown begins.
//
// # Limits worth knowing
//
//   - No service registration is built in. grpcx snapshots gsvc's registry
//     when the server is constructed; call gsvc.SetRegistry before
//     construction to register. Without one, grpcx installs its file
//     resolver for clients but registers no service.
//   - Observability is native. grpcx installs its tracing interceptors on
//     every server; they export only after a global OpenTelemetry provider is
//     installed. The starter adds no switches.
//   - No policy is built in. Recovery, access logs, health and business
//     interceptors belong to the application's Server bean.
package StarterGoFrameGRPC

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
	starter.Component("goframe-grpc",
		starter.Kind("goframe-grpc"),
		starter.Claims("${spring.goframe-grpc}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix: one
	// process may run http, grpc, tcp and ws entries that share an entry
	// name.
	gs.Module(gs.OnProperty("spring.goframe-grpc"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.goframe-grpc}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("goframe-grpc." + name)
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
		log.Error(ctx, log.TagAppDef, err, "goframe-grpc create server failed")
		return nil, errutil.Explain(err, "goframe-grpc: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "goframe-grpc: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
