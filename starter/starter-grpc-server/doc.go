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

// Package StarterGRPCServer registers gRPC servers as Go-Spring starter beans.
// Each "${spring.grpc.<name>}" entry becomes one [ServerStarter] bean,
// exported as a gs.Server named "grpc.<name>".
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.grpc.api.addr=:9494
//
// [Config] carries the transport settings — connection timeout, message sizes,
// concurrent streams, keepalive and the server-side TLS block.
//
// Every entry requires exactly one [Server] bean, named after the
// entry: spring.grpc.api is served by the bean named "api", and an entry
// without one fails construction. There is no selection key. The bundled
// [NewInstance] is the standard assembly — a bare *grpc.Server with
// [Config.ServerOptions] applied — and registers no service; it is not
// registered as a bean. The application's Server bean calls it and registers
// its services on what comes back:
//
//	type apiServer struct{ svc *EchoService }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		proto.RegisterEchoServiceServer(instance.GRPC, s.svc)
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
// [Server] is the one code seam, and it owns the full assembly. Services go
// on the native server [Instance.GRPC]; a Server bean that wants interceptors
// or other grpc.ServerOptions calls [Config.ServerOptions], appends its own,
// builds the *grpc.Server and returns its own [Instance]. The lifecycle
// contract is the starter's: [ServerStarter.Run] binds before the ready
// signal, [ServerStarter.Stop] drains. Do not add policy in the starter:
// recovery, tracing, metrics, interceptors, the health service and the like
// belong to the application's Server bean, which means them. Never branch on
// the name a Server bean is handed — a server with different services is
// another Server bean, named after its own entry.
//
// # Lifecycle
//
// A misconfigured TLS block or an error from the [Server] bean fails at
// construction. [ServerStarter.Run] binds the listener immediately — a port
// conflict fails at startup — and serves after the readiness signal.
// [ServerStarter.Stop] drains in-flight RPCs through grpc.Server.GracefulStop.
//
// # Limits worth knowing
//
//   - The server is bare: grpc.NewServer gets only [Config.ServerOptions], so
//     no interceptor is installed and no service is registered unless the
//     application adds it. Recovery, tracing, metrics, access logs,
//     interceptors and the grpc_health_v1 service are the application's
//     Server bean's.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
//   - ca-file means mTLS: when set, the server requires and verifies client
//     certificates.
//   - Options have no per-service override. They are server-wide, because they
//     are properties of the *grpc.Server the standard assembly builds.
package StarterGRPCServer
