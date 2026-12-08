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

// Package StarterThrift adapts a Thrift TSimpleServer to the Go-Spring server
// lifecycle: [NewServer] wires the application's thrift.TProcessor to the
// configured transport, protocol and address, and [Server] serves on the
// readiness signal and stops on shutdown.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and wraps the processor with no middleware, so importing it is inert.
// The processor IS the application's hook — services, logging, recovery and
// governance are layered by wrapping it — and the application exports the
// server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.thrift.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.thrift.server.addr"))
//
//	func NewServer(cfg StarterThrift.Config) (*StarterThrift.Server, error) {
//		return StarterThrift.NewServer(cfg, proto.NewEchoServiceProcessor(&EchoService{}))
//	}
//
// Do not add middleware or policy here: recovery, tracing, metrics, access
// logs and governance belong to the application that means them.
package StarterThrift
