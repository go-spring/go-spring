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
// kratos.App per configured entry, and native kratos.Option values for the
// process-wide pieces.
//
// # Configuration
//
// Each "${spring.kratos-grpc.<name>}" entry is one server:
//
//	spring.kratos-grpc.api.addr=127.0.0.1:9000
//	spring.kratos-grpc.api.register-func=apiRegister
//
// [Config] carries only the endpoint and identity: the listen address (the one
// required key), an optional app name, network and per-request timeout. Kratos
// has no runtime config-file format; its native configuration beyond these is
// expressed as code, not as Go-Spring keys.
//
// Several entries in one process are supported — kratos itself runs several
// transports, each with its own listener and port. The bean each entry
// produces is named "<family>.<name>" ("kratos-grpc.api"): a process runs many
// server families, and an http, grpc or ws entry may share the same instance
// name, so a bare name would collide across families.
//
// # Registering services
//
// The starter registers no service. The application must provide a
// [RegisterFunc] bean, called once per entry with that entry's name; a
// configured entry without one fails at dependency resolution instead of
// silently serving nothing. The entry's ${register-func} key selects the bean
// by explicit config (empty = the single RegisterFunc bean in the container):
//
//	gs.Provide(func(repo *Repo) StarterKratosGRPC.RegisterFunc {
//		return func(name string, s *StarterKratosGRPC.Server) error {
//			pb.RegisterGreeterServer(s.GRPC(), &Greeter{repo: repo})
//			return nil
//		}
//	})
//
// One bean may serve every entry when its function dispatches on name.
// Recovery, tracing, metrics, access logs and interceptors are installed by the
// application on the native server inside RegisterFunc, e.g.
// s.GRPC().Use("/*", recovery.Recovery()).
//
// # Native app options
//
// [OptionsFunc] contributes native kratos.Option values to the kratos.App:
// registries (kratos.Registrar), metadata, start/stop hooks and the like. The
// starter registers a no-op default; an application bean of the same type
// replaces it (OnMissingBean). An error stops construction.
//
// Middleware is not an app option in kratos; it belongs on the transport
// server inside [RegisterFunc].
//
// # Lifecycle
//
// newServer builds the native transport, the kratos.App and the options, then
// hands the live server to [RegisterFunc]. An OptionsFunc error or a
// registration error fails construction. Run starts app.Run after the readiness
// signal; kratos binds the listener there, so a port conflict surfaces at Run.
// Stop signals Run, which tears the App down with app.Stop.
//
// # Limits worth knowing
//
//   - The transport is bare. Recovery, tracing, metrics, request logging, the
//     kratos log bridge and governance are not installed; the application adds
//     them, which means owning their policy.
//   - No TLS key. Kratos expresses TLS as a native transport option; the
//     starter's config is endpoint and identity only, and OptionsFunc is an
//     app-level kratos.Option seam, so TLS must be configured by a future
//     transport-option seam rather than mirrored as a Go-Spring key.
//   - A port conflict is found at Run, not at construction. The address is not
//     probed before the kratos.App starts.
package StarterKratosGRPC
