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

// Package StarterThrift registers Thrift servers as Go-Spring starter beans.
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
// contract is the starter's: [ServerStarter.Run] assembles the TSimpleServer
// from [Instance.Config] and listens before the ready signal,
// [ServerStarter.Stop] interrupts it. Do not add policy in the starter:
// processor middleware, tracing, metrics, access logs and the like belong to
// the application's Server bean, which means them. Never branch on the name a
// Server bean is handed — a server with a different processor is another
// Server bean, named after its own entry.
//
// # Lifecycle
//
// An unknown protocol or transport, or an error from the [Server] bean, fails
// at construction. An instance with no processor fails at
// [ServerStarter.Run]. Run assembles the TSimpleServer, listens before the
// readiness signal — a port conflict or a bad TLS block fails there — and
// serves once the signal comes, until Stop. [ServerStarter.Stop] interrupts the
// accept loop and waits for in-flight connections through TSimpleServer.Stop.
//
// # Limits worth knowing
//
//   - Protocol and transport must match the client; a mismatch corrupts the
//     wire.
//   - The TLS block is read when Run builds the transport, not at
//     construction. cert-file and key-file are the server pair; ca-file means
//     mTLS, requiring and verifying client certificates.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
package StarterThrift
