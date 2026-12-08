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

// Package StarterGoFrameHTTP adapts goframe's *ghttp.Server to the Go-Spring
// server lifecycle: [NewServer] builds the server, applies the application's
// [ServiceRegister] inside goframe's response-wrapping router group and wraps
// it in a [Server] that starts on the readiness signal and stops gracefully.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and installs no logger bridge, metrics endpoint or registry, so
// importing it is inert. The application owns its routes and middleware, and
// exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.http.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.http.server.addr"))
//
//	func NewServer(cfg StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
//		return StarterGoFrameHTTP.NewServer(cfg, register)
//	}
//
// Do not add middleware or policy here: recovery, tracing, CORS and the like
// belong to the application that means them.
package StarterGoFrameHTTP
