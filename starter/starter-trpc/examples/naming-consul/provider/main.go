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
// Command provider is one instance of the Greeter service. Run it several
// times with different PROVIDER_INSTANCE and PROVIDER_PORT values: each
// registers itself into Consul under the same service name, and the plugin's
// TCP health check keeps it listed only while it serves.
//
// trpc_go.yaml does the registering: the naming plugin is configured under
// "plugins", and the framework finds it by the service entry's name. The
// instance name and address come from the environment, which tRPC-Go expands
// in the file.
package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/examples/naming-consul/idl"
	_ "trpc.group/trpc-go/trpc-naming-consul"
)

func init() {
	gs.Provide(func() StarterTRPC.Server { return apiServer{} }).Name("trpc")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greetpb.RegisterGreeterService(s, &greeter{instance: os.Getenv("PROVIDER_INSTANCE")})
	return s, nil
}

// greeter answers with its own instance name, so a caller can tell which
// instance the load balancer picked.
type greeter struct {
	instance string
}

func (g *greeter) SayHi(ctx context.Context, req *greetpb.SayHiRequest) (*greetpb.SayHiReply, error) {
	return &greetpb.SayHiReply{Greeting: "Hi, " + req.Name + "!", Instance: g.instance}, nil
}

func main() {
	gs.Run()
}

// init sets the working directory of the application to the directory
// where this source file was built, so the configuration files are found
// next to it. A binary built elsewhere keeps its working directory: the
// smoke test runs it from the directory it wants.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}
