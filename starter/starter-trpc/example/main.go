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

// Command example is starter-trpc's example: the application exports the
// server itself and registers its service through the ServiceRegister it
// passes to StarterTRPC.NewServer. The app self-asserts a real tRPC call and
// exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greet "go-spring.org/starter-trpc/example/idl"
	"trpc.group/trpc-go/trpc-go/client"
	"trpc.group/trpc-go/trpc-go/server"
)

func init() {
	// The component registers nothing; the application exports the server
	// bean and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.trpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.trpc.server.addr"))
}

// NewServer builds the server from ${spring.trpc.server} and registers the
// example's service.
func NewServer(cfg StarterTRPC.Config) (*StarterTRPC.Server, error) {
	return StarterTRPC.NewServer(cfg, registerServices)
}

// registerServices binds GreetServiceImpl onto the tRPC server via the
// generated greet.RegisterGreetServiceService.
func registerServices(s *server.Server) {
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{})
}

// GreetServiceImpl implements the GreetService defined in greet.proto.
type GreetServiceImpl struct{}

// Greet returns a greeting for the request name.
func (s *GreetServiceImpl) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{Greeting: "Hello, " + req.Name + "!"}, nil
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest dials the server and asserts a round-trip. The example is
// direct-connect (no service registry): the client reaches the provider by
// address via the "ip://" target scheme instead of by discovery. fail exits
// non-zero.
func runTest() {
	proxy := greet.NewGreetServiceClientProxy(client.WithTarget(appTarget))

	resp, err := proxy.Greet(context.Background(), &greet.GreetRequest{Name: "Go-Spring"})
	if err != nil {
		fail("call Greet: %v", err)
	}
	fmt.Println("response from server:", resp.Greeting)
	if want := "Hello, Go-Spring!"; resp.Greeting != want {
		fail("unexpected greeting: got %q want %q", resp.Greeting, want)
	}
}

const appTarget = "ip://127.0.0.1:8000"

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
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
