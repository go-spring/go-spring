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

// Package StarterGoZeroZRPC runs one go-zero zrpc server as a Go-Spring starter
// bean, following go-zero's own model: a native RpcServerConf and one server
// per process.
//
// # Configuration
//
// The starter binds the endpoint and points at a native go-zero config file:
//
//	spring.go-zero-zrpc.addr=127.0.0.1:8081
//	spring.go-zero-zrpc.config-file=etc/greet.yaml
//
// The file is loaded with go-zero's own conf.Load, so its key names, embedded
// ServiceConf fields and `json:"default=..."` values behave exactly as go-zero
// documents them. It is the one path for every RpcServerConf field: etcd
// registration, health, timeouts, auth, the built-in middleware switches, the
// tracing and metrics agents. There is no second, code-level mirror of those
// fields.
//
// Addr always owns the endpoint: the file's ListenOn is replaced. Name
// overrides the file's Name; when neither is set the service is called
// "go-zero". Without a file, go-zero's defaults still apply.
//
// # Registering services
//
// The starter registers no service. The application must provide a
// [RegisterFunc] bean, called once with the effective service name; a
// configured server without one fails at startup instead of silently serving
// nothing:
//
//	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.RegisterFunc {
//		return func(name string, s *grpc.Server) error {
//			greet.RegisterGreetServer(s, provider)
//			return nil
//		}
//	})
//
// [OptionsFunc] is the native gRPC options hook: TLS credentials, interceptors
// and message-size limits. It is not a second config path; RpcServerConf fields
// belong to the file.
//
// # Register-callback timing
//
// zrpc runs its register callback inside Start, when the *grpc.Server exists,
// not when the server is constructed. A RegisterFunc error therefore cannot
// fail construction: Run reports it as a start failure and the application
// shuts down.
//
// # Limits worth knowing
//
//   - One zrpc server per process. go-zero's shutdown phase, logx and the
//     metrics agent are process-wide, so the starter exposes one entry and no
//     instance level.
//   - A port conflict is found late, and as a panic. go-zero reports an address
//     it cannot listen on by panicking out of Start.
//   - Shutdown is process-wide. zrpc has no per-server stop; the starter runs
//     proc.Shutdown, the same phase go-zero's signal handler runs.
package StarterGoZeroZRPC
