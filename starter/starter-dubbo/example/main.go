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
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/example/idl/proto"
)

func init() {
	// The starter registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.dubbo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.dubbo.server.addr"))
}

// NewServer builds the server from ${spring.dubbo.server} and registers the
// example's services on it. This example runs without a registry so the smoke
// test needs no external service; to publish the services, add the registry
// here as a native dubbo-go option:
//
//	dubbo.WithRegistry(registry.WithNacos(), registry.WithAddress("127.0.0.1:8848"))
func NewServer(cfg StarterDubbo.Config) (*StarterDubbo.Server, error) {
	return StarterDubbo.NewServer(cfg, register)
}

// register exports the application's services on the dubbo-go server.
func register(svr *server.Server) error {
	return greet.RegisterGreetServiceHandler(svr, &GreetProvider{})
}

// GreetProvider implements the GreetServiceHandler interface generated from
// greet.proto.
type GreetProvider struct{}

// Greet echoes the request name back as the greeting, giving the client a
// deterministic value to assert on.
func (s *GreetProvider) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{Greeting: req.Name}, nil
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "go run . -manual")
}

const appAddr = "127.0.0.1:20000"

// runTest dials the server directly (no registry), calls Greet end-to-end
// and asserts on the result; fail exits non-zero.
func runTest() {
	ctx := context.Background()
	cli, err := client.NewClient(client.WithClientURL(appAddr))
	if err != nil {
		fail("create client: %v", err)
	}
	svc, err := greet.NewGreetService(cli)
	if err != nil {
		fail("create greet service: %v", err)
	}
	resp, err := svc.Greet(ctx, &greet.GreetRequest{Name: "Hello, Dubbo-Go!"})
	if err != nil {
		fail("call Greet: %v", err)
	}
	if resp.Greeting != "Hello, Dubbo-Go!" {
		fail("unexpected greeting: got %q", resp.Greeting)
	}
	fmt.Println("Response from server:", resp.Greeting)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
