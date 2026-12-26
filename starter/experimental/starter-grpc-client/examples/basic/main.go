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

// Package main is starter-grpc-client's basic example: one Echo call through
// the injected dialer to a single in-process backend. Discovery, load
// balancing, eviction and governance each live in their own sibling example.
package main

import (
	"context"
	"fmt"
	"net"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGRPCClient "go-spring.org/starter-grpc-client"
	"go-spring.org/starter-grpc-client/examples/basic/idl/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Service consumes the dialer bean the starter registers as "grpc-client".
type Service struct {
	Client *StarterGRPCClient.Client `autowire:"grpc-client"`
}

type echoServer struct {
	proto.UnimplementedEchoServiceServer
}

func (*echoServer) Echo(_ context.Context, req *proto.EchoRequest) (*proto.EchoResponse, error) {
	return &proto.EchoResponse{Message: "echo: " + req.Message}, nil
}

func main() {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		smoke.Fail("listen: %v", err)
	}
	srv := grpc.NewServer()
	proto.RegisterEchoServiceServer(srv, &echoServer{})
	go func() { _ = srv.Serve(lis) }()

	// The dialer resolves service names through a discovery backend; a static
	// backend with one healthy endpoint is the smallest setup for a direct call.
	gs.Provide(func() (discovery.Discovery, error) {
		return discovery.NewStaticDiscovery(discovery.Endpoint{Addr: lis.Addr().String(), Healthy: true}), nil
	}).Name("default")
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the basic gRPC client smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	conn, err := ts.Service.Client.Dial("echo", "",
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial: %v", err)
	}
	defer conn.Close()

	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := proto.NewEchoServiceClient(conn).Echo(callCtx, &proto.EchoRequest{Message: "hello"}, grpc.WaitForReady(true))
	if err != nil {
		smoke.Fail("echo: %v", err)
	}
	if resp.Message != "echo: hello" {
		smoke.Fail("unexpected echo response: %q", resp.Message)
	}
	fmt.Printf("basic OK: echo=%q\n", resp.Message)
}
