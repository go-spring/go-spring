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

// Command provider is one instance of the Greeter service on Polaris. Run
// it with different PROVIDER_INSTANCE, PROVIDER_PORT and PROVIDER_WEIGHT
// values: each registers itself under the same service name with its own
// weight, and sends a heartbeat that keeps it listed.
//
// trpc_go.yaml does the registering; the instance's address and weight come
// from the environment, which tRPC-Go expands in the file.
package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/examples/naming-polaris/idl"
	_ "trpc.group/trpc-go/trpc-naming-polarismesh"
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
// next to it. A binary built elsewhere keeps its working directory.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}
