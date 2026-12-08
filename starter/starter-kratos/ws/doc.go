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

// Package StarterKratosWS adapts a kratos-transport WebSocket server to the
// Go-Spring server lifecycle: [NewServer] builds the native transport server,
// applies the application's [ServiceRegister], wraps it in a kratos.App and
// returns a [Server] that runs the App on the readiness signal and stops it
// gracefully.
//
// WebSocket carries application-defined framed messages, not proto RPCs, and
// has no middleware chain. The github.com/tx7do/kratos-transport dependency
// (pinned to v1.3.1, see NewServer) is quarantined here so applications that
// only need HTTP or gRPC never link it.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and installs no logger or registrar, so importing it is inert. The
// application owns its message handlers and discovery, and exports the server
// itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kratos.ws.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kratos.ws.server.addr"))
//
//	func NewServer(cfg StarterKratosWS.Config) (*StarterKratosWS.Server, error) {
//		return StarterKratosWS.NewServer(cfg, register)
//	}
package StarterKratosWS
