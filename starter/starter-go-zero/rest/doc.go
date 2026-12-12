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
// bean. The application configures the address in ${spring.go-zero-rest},
// contributes a [RegisterFunc] to mount its routes and, when it needs native
// options, an [OptionsFunc] to shape the rest.RestConf.
//
// The starter mounts no route and registers no middleware: assembly is the
// application's job. It binds only addr and name. Everything else the native
// RestConf carries — TLS, timeouts, CORS, middlewares and the go-zero
// tracing/metrics agents — is set by the [OptionsFunc]:
//
//	func init() {
//		gs.Provide(func(ctrl *Controller) StarterGoZeroREST.RegisterFunc {
//			return func(s *rest.Server) error {
//				s.AddRoutes(routes(ctrl))
//				return nil
//			}
//		})
//		gs.Provide(func() StarterGoZeroREST.OptionsFunc {
//			return func(c StarterGoZeroREST.Config, conf *rest.RestConf) error {
//				conf.CertFile = "server.crt"
//				conf.KeyFile = "server.key"
//				return nil
//			}
//		})
//	}
//
// Without a [RegisterFunc] bean the starter creates no server.
//
// Do not add middleware or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterGoZeroREST
