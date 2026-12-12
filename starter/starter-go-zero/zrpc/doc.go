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
// bean. The application configures the address in ${spring.go-zero-zrpc},
// contributes a [RegisterFunc] to register its services and, when it needs
// native options, an [OptionsFunc] to shape the zrpc.RpcServerConf and the
// grpc.ServerOptions.
//
// The starter registers no service: assembly is the application's job. It
// binds only addr and name. Everything else the native RpcServerConf carries —
// the etcd registry (Etcd), timeouts, auth, middlewares and the go-zero
// tracing/metrics agents — is set by the [OptionsFunc], while TLS and other
// gRPC options come back as grpc.ServerOption values:
//
//	func init() {
//		gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.RegisterFunc {
//			return func(s *grpc.Server) error {
//				greet.RegisterGreetServer(s, provider)
//				return nil
//			}
//		})
//		gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
//			return func(c StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
//				conf.Etcd = discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet.rpc"}
//				return []grpc.ServerOption{grpc.Creds(creds)}, nil
//			}
//		})
//	}
//
// Without a [RegisterFunc] bean the starter creates no server.
//
// Do not add middleware or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterGoZeroZRPC
