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

// Package StarterGRPCServer registers gRPC servers as Go-Spring starter beans.
// Each "${spring.grpc.<name>}" entry becomes one [Server] bean exported as a
// gs.Server. The starter owns the listener and the *grpc.Server built from
// [Config] (sizes, keepalive, TLS); the application supplies a [RegisterFunc]
// bean that registers its services:
//
//	gs.Provide(func(svc *EchoService) StarterGRPCServer.RegisterFunc {
//		return func(name string, s *StarterGRPCServer.Server) error {
//			proto.RegisterEchoServiceServer(s.GRPC(), svc)
//			return nil
//		}
//	})
//
// Without a RegisterFunc bean the starter creates no server. When several
// RegisterFunc beans coexist, each entry names the one it uses via its
// ${register-func} key; an empty key is fine only while a single bean exists.
//
// Interceptors and other construction-time server options have no code seam yet:
// the *grpc.Server is built from [Config], which covers sizes, keepalive and
// TLS. Do not add policy here — recovery, tracing, metrics, access logs, health
// and governance belong to the application's RegisterFunc, which means them.
package StarterGRPCServer
