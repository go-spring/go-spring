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

// Package StarterKitex adapts a Kitex server to the Go-Spring server
// lifecycle: [NewServer] builds the native server.Server, applies the
// application's [ServiceRegister] and wraps it in a [Server] that serves on
// the readiness signal and stops gracefully.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and ships no middleware, so importing it is inert. The application
// owns services, middleware, registry and observability through the
// [ServiceRegister] and the native server.Option it passes in, and exports
// the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kitex.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kitex.server.addr"))
//
//	func NewServer(cfg StarterKitex.Config) (*StarterKitex.Server, error) {
//		return StarterKitex.NewServer(cfg, register)
//	}
//
// Do not add middleware or policy here: access logs, tracing, metrics and
// service registration belong to the application that means them.
package StarterKitex
