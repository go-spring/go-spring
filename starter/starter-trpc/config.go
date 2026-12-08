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

package StarterTRPC

// Config is the tRPC server's listen settings, bound from
// ${spring.trpc.server}. Addr must be explicitly configured; the server does
// not start without it.
//
// tRPC-Go's own trpc.NewServer reads a trpc_go.yaml and owns configuration
// globally. This component takes the other fork: it builds a trpc.Config
// programmatically from these Go-Spring properties and hands it to
// trpc.NewServerWithConfig, so there is no trpc_go.yaml and all config lives
// in conf/app.properties like every other Go-Spring service.
type Config struct {
	// Addr is the host:port the service listens on, split into tRPC's IP/Port.
	Addr string `value:"${addr}" expr:"$ != ''"`
	// Name is the fully-qualified tRPC service name (trpc.app.server.service).
	// It must match the callee name baked into the generated client stub.
	Name string `value:"${name:=trpc.helloworld.greet.GreetService}"`
	// Network and Protocol default to tRPC's own tcp + trpc wire protocol. tRPC
	// does not repair an empty Network, so a Config built in code must set it.
	Network  string `value:"${network:=tcp}"`
	Protocol string `value:"${protocol:=trpc}"`
}
