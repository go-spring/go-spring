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

// Package StarterGoZeroZRPC runs one go-zero zRPC server as a Go-Spring
// starter bean, following go-zero's own model: a native RpcServerConf and one
// server per process.
//
// # Configuration
//
// The starter binds the endpoint and points at a native go-zero config file:
//
//	spring.go-zero-zrpc.addr=127.0.0.1:8081
//	spring.go-zero-zrpc.config-file=etc/greet.yaml
//	spring.go-zero-zrpc.driver=api
//
// The file is loaded with go-zero's own conf.Load and is the one path for
// every RpcServerConf field: the service name, etcd registration, timeouts,
// health, auth, middlewares and the tracing/metrics agents. Addr still owns
// the endpoint: the file's ListenOn is replaced by Addr.
//
// # Building the server
//
// The starter registers no service. It registers the bundled [DefaultDriver]
// — [NewServer] on the native RpcServerConf, nothing registered — and the
// application provides a [Driver] bean. zrpc builds the *grpc.Server when the
// server starts, not when it is constructed, so services are registered
// through a [ServiceRegistrar] the driver hands to [NewServer], and native
// grpc.ServerOptions (TLS credentials, interceptors, message limits) are
// handed the same way:
//
//	type apiDriver struct{ provider *GreetProvider }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		return NewServer(c, nil, func(_ string, s *grpc.Server) error {
//			return greet.RegisterGreetServer(s, d.provider)
//		}, grpc.MaxRecvMsgSize(4<<20))
//	}
//
//	gs.Provide(func(provider *GreetProvider) Driver { return &apiDriver{provider} }).Name("api")
//
// A ServiceRegistrar error therefore cannot fail construction: it is recorded and
// Run returns it as a start failure.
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
//   - One zRPC server per process. go-zero's shutdown phase, logx and the
//     metrics agent are process-wide, so the starter exposes one entry and no
//     instance level.
//   - A port conflict is found late, and as a panic, the same way as rest.
//   - Shutdown is process-wide, the same way as rest.
//   - A server left on the bundled DefaultDriver registers no service.
package StarterGoZeroZRPC
