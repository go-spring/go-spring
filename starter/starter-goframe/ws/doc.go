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

// Package StarterGoFrameWS adapts goframe's WebSocket support to the Go-Spring
// server lifecycle: [NewServer] builds the *ghttp.Server that owns the
// listener, applies the application's [ServiceRegister] and wraps it in a
// [Server] that starts on the readiness signal and stops gracefully.
//
// goframe has no standalone WebSocket server type: a WebSocket connection
// starts as an HTTP GET whose "Upgrade" header a normal ghttp handler turns
// into a frame stream via r.WebSocket(). So this package wraps the same
// *ghttp.Server as the http sibling; the difference lives in the handler the
// application binds.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and installs no logger bridge or registry, so importing it is inert.
// The application owns the upgrade routes and exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.ws.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.ws.server.addr"))
//
//	func NewServer(cfg StarterGoFrameWS.Config) (*StarterGoFrameWS.Server, error) {
//		return StarterGoFrameWS.NewServer(cfg, register)
//	}
package StarterGoFrameWS
