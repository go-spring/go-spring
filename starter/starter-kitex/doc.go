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
// The starter binds the listener, the service name and the Driver:
//
//	spring.kitex.addr=127.0.0.1:8888
//	spring.kitex.name=echo-service
//	spring.kitex.compatible-unary-middleware=true
//	spring.kitex.driver=api
//
// compatible-unary-middleware is the one native switch bound as a key; it is
// on by default for thrift-generated services, which expect Kitex's generated
// NewServer to add server.WithCompatibleMiddlewareForUnary. The starter builds
// the server itself, so the application sets it here.
//
// Kitex has no runtime config-file format: its native configuration is
// server.Option values. The starter mirrors none of them as Go-Spring keys;
// they go into the application's [Driver], which hands them to [NewServer].
//
// # Building the server
//
// The starter registers the bundled [DefaultDriver] — [NewServer] with
// [Config.ServerOptions] only, no service registered — and mounts no service.
// The application provides a [Driver] bean that registers its services and,
// when it needs native options, supplies them:
//
//	type apiDriver struct{ repo *Repo }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := NewServer(c, server.WithMiddleware(myMiddleware))
//		if err != nil {
//			return nil, err
//		}
//		return s, echoservice.RegisterService(s.Server(), &EchoServiceImpl{repo: d.repo})
//	}
//
//	gs.Provide(func(repo *Repo) Driver { return &apiDriver{repo} }).Name("api")
//
// A driver that needs no native option calls [DefaultDriver.CreateServer] and
// registers on [Server.Server]. There is one server per process: a process
// that serves several Kitex services registers them all from the one Driver.
//
// # Lifecycle
//
// An unresolvable Addr or an error from the [Driver] fails at construction.
// Run starts the server after the readiness signal; Kitex binds the listener
// inside Run, so a port conflict surfaces there. Stop makes Run return.
//
// # Limits worth knowing
//
//   - One server per process. The key family has no instance level.
//   - A port conflict is found at Run time, not at construction.
//   - Middleware policy is the application's. The starter installs nothing,
//     not even recovery.
//   - A server left on the bundled DefaultDriver registers no service.
package StarterKitex
