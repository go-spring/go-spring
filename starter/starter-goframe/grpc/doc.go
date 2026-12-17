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
//
// Package StarterGoFrameGRPC registers goframe gRPC servers as Go-Spring
// starter beans. Each ${spring.goframe-grpc.<name>} entry becomes one [Server]
// bean exported as a gs.Server.
//
// # Configuration
//
// Each entry binds only the endpoint and identity:
//
//	spring.goframe-grpc.api.addr=127.0.0.1:8001
//	spring.goframe-grpc.api.name=goframe-grpc-api
//
// addr is required. name is the service name reported to goframe and, when a
// registry is installed, to that registry. The entry's server bean is named
// "goframe-grpc.<name>". The family prefix is deliberate: one process may run
// http, grpc, tcp and ws entries that share an instance name, and the prefix
// keeps their beans distinct.
//
// # Building the server
//
// The starter mounts nothing. It registers the bundled [DefaultDriver] —
// [NewServer] on [Config] — unconditionally, and the application provides a
// [Driver] bean that builds on it and mounts its services. The entry's
// ${driver} key names the bean (empty = the single Driver bean in the
// container; a family-level spring.goframe-grpc.default-driver sets it for every
// entry):
//
//	type apiDriver struct{ svc *Greeter }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		pb.RegisterGreeterServer(s.GRPC(), d.svc)
//		return s, nil
//	}
//
//	gs.Provide(func(svc *Greeter) Driver { return &apiDriver{svc} }).Name("api")
//
// A server with different routes is another Driver bean, never a branch on the
// name a driver is handed — `scripts/check-driver-name.sh` rejects it. Native
// grpc.ServerOptions (TLS credentials, interceptors, message limits) are work
// inside the driver too: it calls [NewServer] with them, appended after the
// ones [Config.GrpcServerConfig] derives, then registers its services on
// [Server.GRPC].

// # Lifecycle
//
// A bad address or an error from the [Driver] fails at construction. Run calls grpcx's non-blocking Start after the readiness
// signal, and Stop calls the native grpcx Stop (a GracefulStop). grpcx also
// installs its own gproc shutdown handler; Go-Spring still decides when
// shutdown begins.
//
// # Limits worth knowing
//
//   - No service registration is built in. grpcx snapshots gsvc's registry when
//     the server is constructed; call gsvc.SetRegistry before construction to
//     register. Without one, grpcx installs its file resolver for clients but
//     registers no service.
//   - Observability is native. grpcx installs its tracing interceptors on
//     every server; they export only after a global OpenTelemetry provider is
//     installed. The starter adds no switches.
//   - No policy is built in. Recovery, access logs, health and business
//     interceptors belong to the application. Interceptors that must exist at
//     construction and the service registration go through the Driver.
package StarterGoFrameGRPC
