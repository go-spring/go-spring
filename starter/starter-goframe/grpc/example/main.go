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

// Command example is starter-goframe/grpc's example: the application exports
// the server itself and registers its service through the ServiceRegister it
// passes to StarterGoFrameGRPC.NewServer. The component ships no interceptor
// or registry, so the EchoService below is the application's own. The app
// self-asserts a real gRPC call and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/example/idl/echo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func init() {
	// The component registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.grpc.server.addr"))
}

// NewServer builds the server from ${spring.goframe.grpc.server} and
// registers the example's service.
func NewServer(cfg StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	return StarterGoFrameGRPC.NewServer(cfg, register)
}

// EchoServiceImpl implements the EchoService gRPC interface defined in
// idl/echo.proto. Echo returns the request message unchanged, giving the
// client a deterministic value to assert on.
type EchoServiceImpl struct {
	echo.UnimplementedEchoServiceServer
}

func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: req.Message}, nil
}

// register binds EchoServiceImpl onto the raw *grpc.Server via the generated
// echo.RegisterEchoServiceServer.
func register(s grpc.ServiceRegistrar) {
	echo.RegisterEchoServiceServer(s, &EchoServiceImpl{})
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext -d '{\"message\":\"hello\"}' localhost:8001 echo.EchoService/Echo")
}

const appAddr = "127.0.0.1:8001"

// runTest calls the example's service; fail exits non-zero.
func runTest() {
	// Direct-connect: no registry is configured, so dial the bind address.
	conn, err := grpc.NewClient(appAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial failed: %v", err)
	}
	defer conn.Close()

	resp, err := echo.NewEchoServiceClient(conn).Echo(context.Background(), &echo.EchoRequest{Message: "hello"})
	if err != nil {
		fail("echo call failed: %v", err)
	}
	fmt.Println("Response from server:", resp.Message)
	if resp.Message != "hello" {
		fail("unexpected echo message: got %q want %q", resp.Message, "hello")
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
