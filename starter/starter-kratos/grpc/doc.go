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
//	spring.kratos-grpc.api.driver=api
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
// # Building the server
//
// The starter mounts nothing. It registers the bundled [DefaultDriver] —
// [NewServer] on [Config]: the native transport and the kratos.App carrying
// the service name — unconditionally, and the application provides a [Driver]
// bean that builds on it and mounts its services. The entry's ${driver} key
// names the bean (empty = the single Driver bean in the container; a
// family-level spring.kratos-grpc.default-driver sets it for every entry):
//
//	type apiDriver struct{ repo *Repo }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.GRPC().Use("/*", recovery.Recovery())
//		return s, nil
//	}
//
//	gs.Provide(func(repo *Repo) Driver { return &apiDriver{repo} }).Name("api")
//
// Middleware is installed on the native transport server (GRPC().Use), not
// as an app option. Native kratos.Option values for the kratos.App —
// registries (kratos.Registrar), metadata, start/stop hooks — are work inside
// the driver too: it calls [NewServer] with them, then mounts on the result.
// A server with different services is another Driver bean, never a branch on
// the name a driver is handed — `scripts/check-driver-name.sh` rejects it.
//
// # Lifecycle
//
// [NewServer] builds the native transport, the kratos.App and the options; an
// error from the [Driver] fails construction. Run starts app.Run after the readiness
// signal; kratos binds the listener there, so a port conflict surfaces at Run.
// Stop signals Run, which tears the App down with app.Stop.
//
// # Limits worth knowing
//
//   - The transport is bare. Recovery, tracing, metrics, request logging, the
//     kratos log bridge and governance are not installed; the application adds
//     them, which means owning their policy.
//   - No TLS key. Kratos expresses TLS as a native transport option; the
//     starter's config is endpoint and identity only, so a driver that needs
//     TLS builds the transport with the native package itself and hands it to
//     the kratos.App through NewServer's option list, rather than the starter
//     mirroring it as a Go-Spring key.
//   - A port conflict is found at Run, not at construction. The address is not
//     probed before the kratos.App starts.
package StarterKratosGRPC
