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

// Package StarterGin registers Gin servers as Go-Spring starter beans. Each
// "${spring.gin.<name>}" entry becomes one [Server] bean, named after the
// entry and exported as a gs.Server.
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.gin.api.addr=127.0.0.1:8000
//	spring.gin.api.driver=api
//
// [Config] carries the listener settings — read, write and idle timeouts and
// the server-side TLS block. The entry's ${driver} key names the [Driver] bean
// that assembles the server; an entry without it inherits
// spring.gin.default-driver, and an empty value means the single Driver bean
// in the container.
//
// The starter registers the bundled [DefaultDriver] unconditionally. It is the
// standard assembly — a bare engine, an http.Server configured from Config and
// TLS — and mounts no route: the application contributes a Driver bean that
// builds on it and mounts its routes and middleware:
//
//	type apiDriver struct{ repo *Repo }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.Engine().GET("/greet", func(c *gin.Context) { c.JSON(200, repo.Greet()) })
//		return s, nil
//	}
//
//	gs.Provide(func(repo *Repo) Driver { return &apiDriver{repo} }).Name("api")
//
// # Building the server
//
// [Driver] is the one code seam, and it owns the full assembly. Routes,
// middleware and per-engine tuning live on the mutable engine [Server.Engine]
// returns; a driver that wants a different engine, a different http.Server or
// a wrapped listener builds them itself and owns the lifecycle contract
// ([Server.Run] binds before the ready signal, [Server.Stop] drains). Do not
// add policy in the starter: recovery, tracing, request IDs, CORS and the like
// belong to the application's Driver, which means them. Never branch on the
// name a driver is handed — a server with different routes is another Driver
// bean, selected by the entry's ${driver} key.
//
// # Lifecycle
//
// A misconfigured TLS block or an error from the [Driver] fails at
// construction. Run binds the listener immediately — a port conflict fails at
// startup — and serves after the readiness signal. Stop drains in-flight
// requests through http.Server.Shutdown.
//
// # Limits worth knowing
//
//   - The engine is bare: gin.New() is the bare engine, so nothing is logged
//     or recovered unless the application mounts it. Recovery, request
//     logging, CORS, compression and the like are the application's Driver's.
//   - Two server starters in one process must not share a port; the
//     application assigns non-conflicting addresses.
//   - ca-file means mTLS: when set, the server requires and verifies client
//     certificates.
//   - An entry that resolves to [DefaultDriver] serves with no route (every
//     path answers 404). Unlike a client family's default, a server's default
//     assembly has nothing of the application in it; the condition is visible
//     rather than silent, and the entry's ${driver} key is how it is avoided.
//   - Timeouts have no per-route override. They are server-wide, because they
//     are properties of the listener the standard assembly owns.
package StarterGin
