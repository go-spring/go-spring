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

// Package StarterTRPC adapts a tRPC server to the Go-Spring server lifecycle:
// [NewServer] builds a *server.Server from a programmatic trpc.Config (no
// trpc_go.yaml), applies the application's [ServiceRegister] and wraps it in
// a [Server] that serves on the readiness signal and closes on shutdown.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean, installs no log bridge and ships no filter, so importing it is inert.
// The application owns services and filters inside the [ServiceRegister] it
// passes in, and exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.trpc.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.trpc.server.addr"))
//
//	func NewServer(cfg StarterTRPC.Config) (*StarterTRPC.Server, error) {
//		return StarterTRPC.NewServer(cfg, registerServices)
//	}
//
// Do not add filters or policy here: recovery, tracing, metrics, governance
// and load-test identification belong to the application that means them.
package StarterTRPC
