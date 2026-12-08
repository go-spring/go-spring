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

// Package StarterGRPCServer adapts a gRPC server to the Go-Spring server
// lifecycle: [NewServer] builds a bare *grpc.Server from the transport
// settings, applies the application's [ServiceRegister] and wraps it in a
// [Server] that binds the configured address, serves on the readiness signal
// and stops gracefully.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and ships no interceptor, so importing it is inert. The application
// owns services, interceptors and recovery inside the [ServiceRegister] and
// the grpc.ServerOption values it passes in, and exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.grpc.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.grpc.server.addr"))
//
//	func NewServer(cfg StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
//		return StarterGRPCServer.NewServer(cfg, registerServices)
//	}
//
// Do not add interceptors or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterGRPCServer
