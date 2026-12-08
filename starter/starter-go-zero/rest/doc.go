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
 */ // Package StarterGoZeroREST adapts a go-zero rest.Server (HTTP, and WebSocket
// as an upgrade route on it) to the Go-Spring server lifecycle: [NewServer]
// builds the native rest.Server, applies the application's [HandlerRegister]
// and wraps it in a [Server] that serves on the readiness signal and stops
// gracefully.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and installs no middleware or log bridge, so importing it is inert.
// The application owns routes, middleware and server tuning inside the
// [HandlerRegister] and the native configure functions it passes in, and
// exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.rest.server.addr"))
//
//	func NewServer(cfg StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
//		return StarterGoZeroREST.NewServer(cfg, handlers)
//	}
//
// Do not add middleware or policy here: tracing, metrics, log writers and the
// like belong to the application that means them.
package StarterGoZeroREST
