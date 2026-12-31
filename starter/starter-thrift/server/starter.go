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

// Package StarterThriftServer registers Thrift servers as Go-Spring starter beans.
// Each "${spring.thrift.<name>}" entry becomes one [ServerStarter] bean, named
// after the entry and exported as a gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.thrift.api.addr=:9292
//
// [Config] carries the wire settings — the client timeout, the protocol, the
// transport, the buffer size and the TLS block. Protocol and transport must
// match the client.
//
// Every entry requires exactly one [Server] bean, named after the
// entry: spring.thrift.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — Config with its protocol and
// transport names validated — and binds no processor; it is not registered as
// a bean. The application's Server bean calls it and binds its processor on
// what comes back:
//
//	type apiServer struct{ svc *EchoService }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		instance.Processor = proto.NewEchoServiceProcessor(s.svc)
//		return instance, nil
//	}
//
//	gs.Provide(func(svc *EchoService) Server { return &apiServer{svc} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. The processor
// lives on [Instance.Processor], and a Server bean binds its own there,
// optionally wrapping the generated one in a decorator. The lifecycle
// contract is the starter's: [NewServerStarter] builds the TSimpleServer from
// [Instance.Config], [ServerStarter.Run] listens before the ready signal,
// [ServerStarter.Stop] interrupts it. Do not add policy in the starter:
// processor middleware, tracing, metrics, access logs and the like belong to
// the application's Server bean, which means them. Never branch on the name a
// Server bean is handed — a server with a different processor is another
// Server bean, named after its own entry.
//
// # Lifecycle
//
// An unknown protocol or transport, an error from the [Server] bean, an
// instance with no processor, or a bad TLS block fails at construction. Run
// listens before the readiness signal — a port conflict fails there — and
// serves once the signal comes, until Stop. [ServerStarter.Stop] interrupts
// the accept loop and waits for in-flight connections through
// TSimpleServer.Stop.
//
// # Limits worth knowing
//
//   - Protocol and transport must match the client; a mismatch corrupts the
//     wire.
//   - The TLS block is read at construction. cert-file and key-file are the
//     server pair; ca-file means mTLS, requiring and verifying client
//     certificates.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
package StarterThriftServer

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
	starter.Component("thrift",
		starter.Kind("thrift"),
		starter.Claims("${spring.thrift}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name. The gs.Server bean carries the family prefix, since a
	// process runs many server families and the bare entry name would
	// collide across them.
	gs.Module(gs.OnProperty("spring.thrift"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.thrift}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("thrift." + name)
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
		log.Error(ctx, log.TagAppDef, err, "thrift create server failed")
		return nil, errutil.Explain(err, "thrift: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "thrift: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance)
}
