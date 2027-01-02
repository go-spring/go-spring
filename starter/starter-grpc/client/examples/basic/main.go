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

// Package main is starter-grpc/client's basic example: one Echo call through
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
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGRPCClient "go-spring.org/starter-grpc/client"
	"go-spring.org/starter-grpc/client/examples/basic/idl/proto"
	"go-spring.org/stdlib/goutil"
	"google.golang.org/grpc"
)

// Service consumes the gRPC client bean the example's spring.grpc-client.echo
// entry registers.
type Service struct {
	Client *StarterGRPCClient.Client `autowire:"echo"`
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
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = srv.Serve(lis) }, goutil.InheritCancel)

	// The dialer resolves service names through a discovery backend; a static
	// backend with one healthy endpoint is the smallest setup for a direct call.
	gs.Provide(func() (discovery.Discovery, error) {
		return discovery.NewStaticDiscovery(discovery.Endpoint{Addr: lis.Addr().String(), Healthy: true}), nil
	}).Name("default")
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := proto.NewEchoServiceClient(ts.Service.Client).Echo(callCtx, &proto.EchoRequest{Message: "hello"}, grpc.WaitForReady(true))
	if err != nil {
		smoke.Fail("echo: %v", err)
	}
	if resp.Message != "echo: hello" {
		smoke.Fail("unexpected echo response: %q", resp.Message)
	}
	fmt.Printf("basic OK: echo=%q\n", resp.Message)
}
