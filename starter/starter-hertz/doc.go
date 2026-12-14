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

// Package StarterHertz registers Hertz servers as Go-Spring starter beans. Each
// "${spring.hertz.<name>}" entry becomes one [Server] bean, named after the
// entry and exported as a gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.hertz.api.addr=127.0.0.1:8000
//	spring.hertz.api.register-func=apiRegister
//
// [Config] carries the listener settings — read, write and idle timeouts and
// the server-side TLS block. There is no second, code-level hook for these.
//
// The starter registers no route and installs no middleware. The application
// must provide a [RegisterFunc] bean, called once per server with that
// server's name; a configured server without one fails at startup instead of
// silently serving nothing. The entry's ${register-func} key selects the bean
// by explicit config (empty = the single RegisterFunc bean in the container).
// One bean can serve every server when its function dispatches on the name:
//
//	gs.Provide(func(repo *Repo) StarterHertz.RegisterFunc {
//		return func(name string, s *StarterHertz.Server) error {
//			s.Hertz().GET("/greet", func(_ context.Context, c *app.RequestContext) {
//				c.String(200, repo.Greet())
//			})
//			return nil
//		}
//	})
//
// # Registering routes
//
// [RegisterFunc] receives the live [Server]; routes, middleware and per-engine
// tuning all live there, on the mutable engine [Server.Hertz] returns. Do not
// add policy in the starter: recovery, tracing, request IDs, CORS and the like
// belong to the application's RegisterFunc, which means them.
//
// # Lifecycle
//
// A misconfigured TLS block, an error from [RegisterFunc] or a configured
// server without a RegisterFunc fails at construction. Run starts the engine
// only after the readiness signal, and the engine binds its port there, not at
// construction. Stop drains in-flight requests through the engine's Shutdown.
//
// # Limits worth knowing
//
//   - The engine is bare. Hertz's recovery, request logging, CORS, compression
//     and the like are not installed; the application adds them in its
//     RegisterFunc.
//   - A port conflict is found late, and as a panic. The address is not probed
//     at construction, and the engine reports an address it cannot listen on
//     by panicking out of Run instead of returning an error. Go-Spring's
//     runtime recovers the panic and shuts the application down, so the effect
//     is a failed startup — but Run itself never sees it.
//   - Timeouts have no per-route override. They are server-wide, because they
//     are properties of the engine the starter builds.
package StarterHertz
