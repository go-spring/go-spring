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
// # Registering services
//
// The starter registers no service. The application must provide a
// [RegisterFunc] bean, called once per entry with that entry's name; a
// configured entry without one fails at startup instead of silently serving
// nothing:
//
//	gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
//		return func(name string, s *StarterGoFrameGRPC.Server) error {
//			healthpb.RegisterHealthServer(s.GRPC(), health.NewServer())
//			return nil
//		}
//	})
//
// The entry's ${register-func} key selects the bean by explicit config (empty
// = the single RegisterFunc bean in the container). One bean can serve every
// entry when its function dispatches on the name it is handed.
//
// [OptionsFunc] is the native grpc.ServerOption hook: TLS credentials,
// interceptors and message-size limits that must exist when the server is
// built. The starter registers a no-op default; an application bean of the
// same type replaces it. It is not a second config path — anything goframe
// reads as configuration stays out of it.
//
// # Lifecycle
//
// A bad address, an [OptionsFunc] error or a [RegisterFunc] error fails at
// construction. Run calls grpcx's non-blocking Start after the readiness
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
//     construction go through OptionsFunc; per-service registration through
//     RegisterFunc.
package StarterGoFrameGRPC
