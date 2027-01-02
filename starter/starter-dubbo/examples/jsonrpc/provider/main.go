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

package main

import (
	"context"

	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/jsonrpc/idl"
)

func init() {
	// The starter registers no service: the Server bean named after the entry registers the
	// application's.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("api")
}

// The provider is a long-lived process: smoke.Run() starts the Dubbo server
// built in this file, which publishes itself into etcd, then blocks
// until it receives SIGTERM/SIGINT. Unlike the Triple sibling, discovery
// and the RPC call live in the consumer.
func main() {
	// Nothing to assert here, the consumer calls this provider. Block until
	// the application stops, so that Main keeps it running.
	smoke.Run(func(ctx context.Context) { <-ctx.Done() })
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	// server.WithInterface publishes the provider into etcd under the Java-style
	// dotted interface name; the JSON-RPC HTTP path served on the wire is
	// /<interface-name>, and the JSON-RPC "method" field carries the method name,
	// so cross-language consumers can hand-craft an HTTP POST and invoke the
	// service directly.
	if err := instance.Native.Register(&GreetProvider{}, nil, server.WithInterface(greet.GreetServiceInterface)); err != nil {
		return nil, err
	}
	return instance, nil
}
