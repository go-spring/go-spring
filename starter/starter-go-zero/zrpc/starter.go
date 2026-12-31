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

// Package StarterGoZeroZRPC runs one go-zero zRPC server as a Go-Spring
// starter bean, following go-zero's own model: a native RpcServerConf and one
// server per process. The "${spring.go-zero-zrpc}" block becomes one
// [ServerStarter] bean, named "go-zero-zrpc" and exported as a gs.Server.
//
// # Configuration
//
// The starter binds the endpoint and points at a native go-zero config file:
//
//	spring.go-zero-zrpc.addr=127.0.0.1:8081
//	spring.go-zero-zrpc.config-file=etc/greet.yaml
//
// [Config] carries the listen address, an optional service name and the native
// config file. The file is loaded with go-zero's own conf.Load and is the one
// path for every RpcServerConf field: the service name, etcd registration,
// timeouts, health, auth, middlewares and the tracing/metrics agents. There is
// no second, code-level mirror of those fields.
//
// Addr always owns the endpoint: the file's ListenOn is replaced. Name
// overrides the file's Name; when neither is set the service is called
// "go-zero". Without a file, go-zero's defaults still apply, because conf.Load
// and the starter's no-file path both start from the same defaults.
//
// The process requires exactly one [Server] bean, named "go-zero-zrpc", and a
// process with no Server bean fails construction. There is no selection key.
// The bundled [NewInstance] is the standard assembly — the native RpcServerConf,
// nothing registered — and it is not registered as a bean. zrpc builds the
// *grpc.Server when the server starts, not when it is constructed, so services
// are registered through a [ServiceRegistrar] the Server bean hands to
// NewInstance, and native grpc.ServerOptions (interceptors, message limits)
// are handed the same way, after the grpc.Creds option the tls block turns
// into:
//
//	type apiServer struct{ provider *GreetProvider }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		return NewInstance(config, nil, func(_ string, grpcSvr *grpc.Server) error {
//			return greet.RegisterGreetServer(grpcSvr, s.provider)
//		}, grpc.MaxRecvMsgSize(4<<20))
//	}
//
//	gs.Provide(func(provider *GreetProvider) Server { return &apiServer{provider} }).Name("go-zero-zrpc")
//
// The starter wraps the returned [Instance] as the [ServerStarter], which owns
// the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Services,
// interceptors and the native grpc.ServerOptions live in the Server bean; the
// application's middleware goes in as an interceptor option, and the native
// RpcServerConf fields are not options: they belong to the config file.
//
// NewInstance takes the process-wide *service.ServiceConf as its second
// argument and applies it on top of the file's. A Server bean that wants it
// injects it itself as an optional bean, which is nil when the process sets
// no spring.go-zero.config-file:
//
//	gs.Provide(func(shared *service.ServiceConf) Server { return &apiServer{shared} }, gs.TagArg("?")).Name("go-zero-zrpc")
//
// A bare gs.TagArg("?") binds to the first parameter; when the constructor has
// other parameters before shared, mark its position with gs.IndexArg:
//
//	gs.Provide(func(g *Greeter, shared *service.ServiceConf) Server { ... },
//		gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-zrpc")
//
// Never branch on the name a Server bean is handed; per-process differences
// belong in [Config] and in the config file it names.
package StarterGoZeroZRPC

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
	// go-zero zrpc holds one server per process, so the key has no instance
	// name.
	starter.Component("go-zero-zrpc",
		starter.Kind("go-zero-zrpc"),
		starter.Claims("${spring.go-zero-zrpc}", ""),
		starter.Config[Config](),
	)

	// One gs.Server bean under "${spring.go-zero-zrpc}", built by the [Server]
	// bean named "go-zero-zrpc". A process with no go-zero-zrpc configuration
	// registers no beans.
	gs.Module(gs.OnProperty("spring.go-zero-zrpc"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.go-zero-zrpc}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
			gs.IndexArg(1, gs.ValueArg(c)),
			gs.IndexArg(2, gs.TagArg("go-zero-zrpc")),
		).Name("go-zero-zrpc")
		return nil
	})
}

// newServer builds the gs.Server through the [Server] bean named
// "go-zero-zrpc".
func newServer(ctx context.Context, c Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, "go-zero-zrpc", c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "go-zero zrpc create server failed")
		return nil, errutil.Explain(err, "go-zero zrpc: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "go-zero zrpc: server bean returned a nil instance")
	}
	return NewServerStarter("go-zero-zrpc", instance), nil
}
