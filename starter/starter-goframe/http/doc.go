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
// Package StarterGoFrameHTTP registers goframe HTTP servers as Go-Spring
// starter beans. Each ${spring.goframe-http.<name>} entry becomes one [Server]
// bean exported as a gs.Server.
//
// # Configuration
//
// Each entry binds only the endpoint and identity:
//
//	spring.goframe-http.api.addr=127.0.0.1:8000
//	spring.goframe-http.api.name=goframe-http-api
//
// addr is required. name is the goframe server name and must be unique among
// the goframe HTTP servers in the process: ghttp keeps its *ghttp.Server
// instances in a named registry, so two entries sharing a name are the same
// server. TLS and every other transport detail are native goframe code and
// belong to the application's [Driver] (for example EnableHTTPS); the
// starter adds no parallel keys for them.
//
// The server bean is named "goframe-http.<name>". The family prefix is
// deliberate: one process may run http, grpc, tcp and ws entries that share an
// instance name, and the prefix keeps their beans distinct.
//
// # Building the server
//
// The starter mounts nothing. It registers the bundled [DefaultDriver] —
// [NewServer] on [Config] — unconditionally, and the application provides a
// [Driver] bean that builds on it and mounts its routes and middleware. The entry's
// ${driver} key names the bean (empty = the single Driver bean in the
// container; a family-level spring.goframe-http.default-driver sets it for every
// entry):
//
//	type apiDriver struct{ svc *Greeter }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.HTTP().BindHandler("/", handler)
//		return s, nil
//	}
//
//	gs.Provide(func(svc *Greeter) Driver { return &apiDriver{svc} }).Name("api")
//
// A server with different routes is another Driver bean, never a branch on the
// name a driver is handed — `scripts/check-driver-name.sh` rejects it.
//
// # Lifecycle
//
// An error from the [Driver] is a construction error. Run starts the server
// after the readiness signal; ghttp binds its listener there, not at
// construction. Stop calls the native Shutdown, draining in-flight requests,
// and Run then returns nil.
//
// # Limits worth knowing
//
//   - name is a process-wide key. goframe keeps every *ghttp.Server in one
//     named registry, so two entries (or an http and a ws entry) sharing name
//     are the same server. Give each entry a distinct name.
//   - No policy is built in. Recovery, CORS, auth, health, tracing
//     configuration and the response envelope belong to the application's
//     Driver, which means them.
//   - The response envelope is the application's. The starter wraps nothing;
//     ghttp.MiddlewareHandlerResponse is a choice the Driver makes.
package StarterGoFrameHTTP
