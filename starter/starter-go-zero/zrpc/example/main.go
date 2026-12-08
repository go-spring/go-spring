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
// Command example is starter-go-zero/zrpc's example: the application exports
// the server itself and registers its services through the ServiceRegister it
// passes to StarterGoZeroZRPC.NewServer. The app self-asserts with a real gRPC
// client and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func init() {
	// The starter registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.zrpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.zrpc.server.addr"))
}

// NewServer builds the server from ${spring.go-zero.zrpc.server} and
// registers the example's services on the native grpc.Server.
func NewServer(cfg StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	return StarterGoZeroZRPC.NewServer(cfg, register)
}

// register owns the service table. gRPC's built-in Health service ships
// generated code in the grpc module, so the example needs no protoc/goctl
// step while still exercising the full server wiring; swap it for
// RegisterYourServer(...) with your own pb-generated service in a real
// project.
func register(s *grpc.Server) {
	healthpb.RegisterHealthServer(s, health.NewServer())
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check")
}

// runTest checks the health service with a real gRPC client; fail exits
// non-zero.
func runTest() {
	conn, err := grpc.NewClient("127.0.0.1:8081",
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		fail("health check: %v", err)
	}
	fmt.Println("Health status from server:", resp.Status)
	if resp.Status != healthpb.HealthCheckResponse_SERVING {
		fail("unexpected health status: got %v", resp.Status)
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
