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

// Package StarterGoZeroREST runs one go-zero REST server as a Go-Spring starter
// bean, following go-zero's own model: a native RestConf and one server per
// process.
//
// # Configuration
//
// The starter binds the endpoint and points at a native go-zero config file:
//
//	spring.go-zero-rest.addr=127.0.0.1:8888
//	spring.go-zero-rest.config-file=etc/api.yaml
//	spring.go-zero-rest.driver=api
//
// The file is loaded with go-zero's own conf.Load, so its key names, embedded
// ServiceConf fields and `json:"default=..."` values behave exactly as go-zero
// documents them. It is the one path for every RestConf field: TLS, timeouts,
// max connections/bytes, the built-in middleware switches, the tracing and
// metrics agents. There is no second, code-level mirror of those fields.
//
// Addr always owns the endpoint: the file's Host and Port are replaced. Name
// overrides the file's Name; when neither is set the service is called
// "go-zero". Without a file, go-zero's defaults still apply, because conf.Load
// and the starter's no-file path both start from the same defaults.
//
// # Building the server
//
// The starter mounts no route and registers no middleware. It registers the
// bundled [DefaultDriver] — [NewServer] on the native RestConf, nothing
// mounted — and the application provides a [Driver] bean that builds on it and
// mounts its routes:
//
//	type apiDriver struct{ ctrl *Controller }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		routes(s.REST(), d.ctrl)
//		return s, nil
//	}
//
//	gs.Provide(func(ctrl *Controller) Driver { return &apiDriver{ctrl} }).Name("api")
//
// Routes, middleware (s.Use) and per-engine tuning all live in the driver. A
// driver that needs native rest.RunOptions — custom 404/405 handlers, CORS,
// file or metrics routes — calls [NewServer] with them instead; that is not a
// second config path, RestConf fields belong to the file.
//
// # Lifecycle
//
// A bad config file, a bad address or an error from [Driver] fails at
// construction. Run starts the server after the readiness signal, and go-zero
// binds the listener there, not at construction. Stop runs go-zero's
// process-wide shutdown phase.
//
// # Limits worth knowing
//
//   - One REST server per process. go-zero's shutdown phase, logx and the
//     metrics agent are process-wide, so the starter exposes one entry and no
//     instance level.
//   - A port conflict is found late, and as a panic. The address is not probed
//     at construction; go-zero reports an address it cannot listen on by
//     panicking out of Start. Go-Spring's runtime recovers the panic and shuts
//     the application down, so the effect is a failed startup.
//   - Shutdown is process-wide. rest.Server has no per-server Stop; the
//     starter runs proc.Shutdown, the same phase go-zero's signal handler runs.
//   - A server left on the bundled DefaultDriver mounts no route.
package StarterGoZeroREST
