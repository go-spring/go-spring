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
// server options rather than by a framework config file. The server is
// registered as one [ServerStarter] bean, named "kitex" and exported as a
// gs.Server.
//
// # Configuration
//
// The starter binds the listener, the service name and one native switch:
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
// server.Option values. The starter mirrors none of them as Go-Spring keys;
// they go into the application's [Server] bean, which hands them to
// [NewInstance].
//
// # Building the server
//
// The process requires exactly one [Server] bean, named "kitex"; without one
// the process fails validation. There is no selection key. The bundled
// [NewInstance] is the standard assembly — [Config.ServerOptions] only, no
// service registered — and is not registered as a bean. The application's
// Server bean calls it and registers its services on [Instance.Server], and
// supplies native options when it needs them:
//
//	type apiServer struct{ repo *Repo }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config, server.WithMiddleware(myMiddleware))
//		if err != nil {
//			return nil, err
//		}
//		return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{repo: s.repo})
//	}
//
//	gs.Provide(func(repo *Repo) Server { return &apiServer{repo} }).Name("kitex")
//
// [Server] owns the full assembly, services and native options included.
// There is one server per process: a process that serves several Kitex
// services registers them all from the one Server bean. The name a Server
// bean is handed is OPAQUE: never branch on it.
//
// # Lifecycle
//
// An unresolvable Addr or an error from the [Server] bean fails at
// construction. Run starts the server after the readiness signal; Kitex binds
// the listener inside Run, so a port conflict surfaces there. Stop makes Run
// return.
//
// # Limits worth knowing
//
//   - One server per process. The key family has no instance level.
//   - A port conflict is found at Run time, not at construction.
//   - Middleware policy is the application's. The starter installs nothing,
//     not even recovery.
//   - The standard assembly registers no service. What the server serves is
//     what the [Server] bean registers on [Instance.Server].
package StarterKitex
