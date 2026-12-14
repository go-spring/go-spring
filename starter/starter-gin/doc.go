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

// Package StarterGin registers Gin servers as Go-Spring starter beans: one
// gs.Server per configured entry, each a bare engine in an http.Server the
// starter owns and the application fills through a [RegisterFunc].
//
// # Configuration
//
// Each "${spring.gin.<name>}" entry becomes one [Server] bean, named after the
// entry and built from [Config]:
//
//	spring.gin.api.addr=127.0.0.1:8000
//	spring.gin.api.register-func=apiRegister
//
// The entry supplies the endpoint (addr, required) and may tune the HTTP
// timeouts and TLS. The starter assumes no endpoint on the application's
// behalf: an entry that omits addr fails at config bind. The server bean is
// named "<name>".
//
// # Registering routes
//
// The starter registers no route and installs no middleware. The application
// must provide a [RegisterFunc] bean, called once per server with that
// server's name; a configured server without one fails at startup instead of
// silently serving nothing. The entry's ${register-func} key selects the bean
// by explicit config (empty = the single RegisterFunc bean in the container).
// One bean can serve every server when its function dispatches on the name:
//
//	gs.Provide(func(repo *Repo) StarterGin.RegisterFunc {
//		return func(name string, s *StarterGin.Server) error {
//			s.Engine().GET("/greet", func(c *gin.Context) { c.JSON(200, repo.Greet()) })
//			return nil
//		}
//	})
//
// With several servers, one named bean per entry is the recommended shape, so
// no single switch grows into an invisible registry. The shapes cannot be
// mixed through the empty key: once more than one RegisterFunc bean exists, an
// entry that omits register-func is an ambiguity error.
//
// # Lifecycle
//
// A misconfigured TLS block, a failing [RegisterFunc] or a port already taken
// fails at construction or when Run binds — never on the first request. Run
// binds the listener immediately and serves after the readiness signal; Stop
// drains in-flight requests through http.Server.Shutdown.
//
// # Limits worth knowing
//
//   - The starter adds no policy: recovery, tracing, request IDs, CORS,
//     compression, security headers, health routes and governance belong to
//     the application's RegisterFunc, which means them. gin.New() is the bare
//     engine, so nothing is logged or recovered unless the application mounts
//     it.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
//   - ca-file means mTLS: when set, the server requires and verifies client
//     certificates.
package StarterGin
