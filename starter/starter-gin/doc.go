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

// Package StarterGin adapts a Gin engine to the Go-Spring server lifecycle:
// [NewServer] builds the engine, applies the application's [RouterRegister] and
// wraps it in an [Server] that binds the configured address, serves on the
// readiness signal and shuts down gracefully.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and ships no middleware, so importing it is inert. The application
// owns routes, middleware and engine tuning inside the [RouterRegister] it
// passes in, and exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.gin.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.gin.server.addr"))
//
//	func NewServer(cfg StarterGin.Config) (*StarterGin.Server, error) {
//		return StarterGin.NewServer(cfg, routes)
//	}
//
// Do not add middleware or policy here: recovery, tracing, request IDs, CORS
// and the like belong to the application that means them.
package StarterGin
