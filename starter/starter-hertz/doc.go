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
//	spring.hertz.api.driver=api
//
// [Config] carries the listener settings — read, write and idle timeouts and
// the server-side TLS block. The entry's ${driver} key names the [Driver] bean
// that assembles the server; an entry without it inherits
// spring.hertz.default-driver, and an empty value means the single Driver bean
// in the container.
//
// The starter registers the bundled [DefaultDriver] unconditionally. It is the
// standard assembly — a bare engine configured from Config (address, timeouts,
// TLS) — and mounts no route: the application contributes a Driver bean that
// builds on it and mounts its routes and middleware:
//
//	type apiDriver struct{ repo *Repo }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.Hertz().GET("/greet", func(_ context.Context, c *app.RequestContext) error { return c.String(200, repo.Greet()) })
//		return s, nil
//	}
//
//	gs.Provide(func(repo *Repo) Driver { return &apiDriver{repo} }).Name("api")
//
// # Building the server
//
// [Driver] is the one code seam, and it owns the full assembly. Routes,
// middleware and per-engine tuning live on the mutable engine [Server.Hertz]
// returns; a driver that wants its own engine options or a wrapped transport
// builds them itself, wraps the engine with [NewServer], and owns and owns the lifecycle contract
// ([Server.Run] serves only after the ready signal, [Server.Stop] drains). Do not
// add policy in the starter: recovery, tracing, request IDs, CORS and the like
// belong to the application's Driver, which means them. Never branch on the
// name a driver is handed — a server with different routes is another Driver
// bean, selected by the entry's ${driver} key.
//
// # Lifecycle
//
// A misconfigured TLS block or an error from the [Driver] fails at
// construction. Run serves only after the readiness signal, and the engine
// binds its port there, not at construction. Stop drains in-flight requests
// through the engine's Shutdown.
//
// # Limits worth knowing
//
//   - The engine is bare. Hertz's recovery, request logging, CORS, compression
//     and the like are not installed; the application adds them in its
//     Driver.
//   - An entry that resolves to [DefaultDriver] serves with no route (every
//     path answers 404). Unlike a client family's default, a server's default
//     assembly has nothing of the application in it; the condition is visible
//     rather than silent, and the entry's ${driver} key is how it is avoided.
//   - Timeouts have no per-route override. They are server-wide, because they
//     are properties of the listener the standard assembly owns.
package StarterHertz
