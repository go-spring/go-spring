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

// Package StarterGoFrameGRPC adapts goframe's grpcx server to the Go-Spring
// server lifecycle: [NewServer] builds the grpcx server, applies the
// application's [ServiceRegister] and wraps it in a [Server] that starts on
// the readiness signal and stops gracefully.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and installs no logger bridge or registry, so importing it is inert.
// The application owns service registration and any gsvc registry it wants
// (set natively through gsvc before construction), and exports the server
// itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.grpc.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.grpc.server.addr"))
//
//	func NewServer(cfg StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
//		return StarterGoFrameGRPC.NewServer(cfg, register)
//	}
//
// Do not add interceptors or policy here: recovery, tracing and the like
// belong to the application that means them.
package StarterGoFrameGRPC
