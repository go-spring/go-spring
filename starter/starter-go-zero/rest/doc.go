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
// # Registering routes
//
// The starter mounts no route and registers no middleware. The application must
// provide a [RegisterFunc] bean, called once with the effective service name;
// a configured server without one fails at startup instead of silently serving
// nothing. Routes, middleware (s.Use) and per-engine tuning all live in it:
//
//	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.RegisterFunc {
//		return func(name string, s *rest.Server) error {
//			s.AddRoutes(routes(ctrl))
//			return nil
//		}
//	})
//
// [OptionsFunc] is the native run-options hook: custom 404/405 handlers, CORS,
// file or metrics routes and the like. It is not a second config path; RestConf
// fields belong to the file.
//
// # Lifecycle
//
// A bad config file, a bad address, an error from [OptionsFunc] or
// [RegisterFunc] fails at construction. Run starts the server after the
// readiness signal, and go-zero binds the listener there, not at construction.
// Stop runs go-zero's process-wide shutdown phase.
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
package StarterGoZeroREST
