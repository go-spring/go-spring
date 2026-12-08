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

// Package StarterGoFrameTCP adapts goframe's *gtcp.Server to the Go-Spring
// server lifecycle: [NewServer] builds the server, applies the application's
// [ServiceRegister] and wraps it in a [Server] that serves on the readiness
// signal and closes the listener on shutdown.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and performs no service registration — gtcp has no notion of gsvc, so
// discovery, if wanted, is the application's. The application owns the
// connection handler and exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.tcp.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.tcp.server.addr"))
//
//	func NewServer(cfg StarterGoFrameTCP.Config) (*StarterGoFrameTCP.Server, error) {
//		return StarterGoFrameTCP.NewServer(cfg, register)
//	}
package StarterGoFrameTCP
