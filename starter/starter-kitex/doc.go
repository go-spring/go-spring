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

// Package StarterKitex runs one Kitex server as a Go-Spring starter bean,
// following Kitex's own model: one server per process, configured by native
// server options rather than by a framework config file.
//
// # Configuration
//
// The starter binds the listener and service name:
//
//	spring.kitex.addr=127.0.0.1:8888
//	spring.kitex.name=echo-service
//	spring.kitex.compatible-unary-middleware=true
//
// compatible-unary-middleware is the one native switch bound as a key; it is
// on by default for thrift-generated services, which expect Kitex's generated
// NewServer to add server.WithCompatibleMiddlewareForUnary. The starter builds
// the server itself, so the application sets it here.
//
// Kitex has no runtime config-file format: its native configuration is
// server.Option values. Those belong in an [OptionsFunc] bean — TLS, registries,
// tracers, suites, middleware and message limits. The starter mirrors none of
// them as Go-Spring keys.
//
// # Registering services
//
// The starter registers no service. The application must provide a
// [RegisterFunc] bean, called once with the configured service name; a
// configured server without one fails at startup instead of silently serving
// nothing:
//
//	gs.Provide(func(repo *Repo) StarterKitex.RegisterFunc {
//		return func(name string, s server.Server) error {
//			return echoservice.RegisterService(s, &EchoServiceImpl{repo: repo})
//		}
//	})
//
// There is one server per process: a process that serves several Kitex services
// registers them all from the one RegisterFunc.
//
// # Lifecycle
//
// An unresolvable Addr or an error from [OptionsFunc] or [RegisterFunc] fails
// at construction. Run starts the server after the readiness signal; Kitex
// binds the listener inside Run, so a port conflict surfaces there. Stop makes
// Run return.
//
// # Limits worth knowing
//
//   - One server per process. The key family has no instance level.
//   - A port conflict is found at Run time, not at construction.
//   - Middleware policy is the application's. The starter installs nothing,
//     not even recovery.
package StarterKitex
