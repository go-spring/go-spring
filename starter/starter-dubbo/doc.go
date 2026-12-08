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

// Package StarterDubbo adapts a dubbo-go server to the Go-Spring server
// lifecycle: [NewServer] builds the dubbo-go instance with the protocol bound
// to the configured address, applies the application's [ServiceRegister] and
// wraps it in a [Server] that serves on the readiness signal and stops with
// the container.
//
// It is a COMPONENT, not a leaf starter: it declares no init(), registers no
// bean and ships no registry, consumer, metrics, tracing, logger bridge or
// governance. Importing it is inert. The application owns service
// registration and every dubbo-go option (registry, shutdown, metrics, ...) it
// passes to [NewServer], and exports the server itself:
//
//	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.dubbo.server}"))).
//		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.dubbo.server.addr"))
//
//	func NewServer(cfg StarterDubbo.Config) (*StarterDubbo.Server, error) {
//		return StarterDubbo.NewServer(cfg, register,
//			dubbo.WithRegistry(registry.WithNacos(), registry.WithAddress("127.0.0.1:8848")))
//	}
//
//	func register(svr *server.Server) error {
//		return greet.RegisterGreetServiceHandler(svr, &GreetProvider{})
//	}
//
// Do not add registries, filters or policies here: they mean something only
// to the application that configures them.
package StarterDubbo
