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
// Command example is starter-kitex's example: the application exports the
// server itself and binds its service through the ServiceRegister it passes to
// StarterKitex.NewServer. The app self-asserts a real kitex client call and
// exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/example/kitex_gen/echo"
	"go-spring.org/starter-kitex/example/kitex_gen/echo/echoservice"
)

func init() {
	// The starter registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kitex.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kitex.server.addr"))
}

// NewServer builds the server from ${spring.kitex.server} and binds the
// example's service on the native Kitex server.
func NewServer(cfg StarterKitex.Config) (*StarterKitex.Server, error) {
	return StarterKitex.NewServer(cfg, register)
}

// register owns the service table.
func register(svr server.Server) error {
	return echoservice.RegisterService(svr, &EchoServiceImpl{})
}

type EchoServiceImpl struct{}

func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: req.Message}, nil
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest round-trips an Echo call through a real kitex client; fail exits
// non-zero.
func runTest() {
	ctx := context.Background()

	cli, err := echoservice.NewClient("echo", client.WithHostPorts("127.0.0.1:8888"))
	if err != nil {
		fail("create client: %v", err)
	}

	resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "Hello, Kitex!"})
	if err != nil {
		fail("call Echo: %v", err)
	}
	fmt.Println("Response from server:", resp.Message)
	if resp.Message != "Hello, Kitex!" {
		fail("unexpected echo body: got %q", resp.Message)
	}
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
