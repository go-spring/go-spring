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

// Command example is the starter-grpc-server example: one configured
// instance, one Server bean, which registers the grpc_health_v1 service and
// the business service below on the server NewInstance builds. The app
// self-asserts a real gRPC call and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGRPCServer "go-spring.org/starter-grpc-server"
	"go-spring.org/starter-grpc-server/example/idl/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.grpc.api).
	gs.Provide(func() StarterGRPCServer.Server { return apiServer{} }).Name("api")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGRPCServer.Config,
	runtime *inbound.Runtime) (*StarterGRPCServer.Instance, error) {
	s, err := StarterGRPCServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	hs := health.NewServer()
	healthpb.RegisterHealthServer(s.GRPC, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	proto.RegisterEchoServiceServer(s.GRPC, &Controller{})
	return s, nil
}

// Controller implements the EchoService. Echo requires the `x-app` metadata
// (rejecting the call otherwise) and attaches a response header
// (`x-handler=echo`) so the client can read handler-side metadata.
type Controller struct {
	proto.UnimplementedEchoServiceServer
}

// Echo returns the request message unchanged.
func (c *Controller) Echo(ctx context.Context, req *proto.EchoRequest) (*proto.EchoResponse, error) {
	app := ""
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-app"); len(v) > 0 {
			app = v[0]
		}
	}
	if app == "" {
		return nil, fmt.Errorf("missing x-app metadata")
	}
	if err := grpc.SetHeader(ctx, metadata.Pairs("x-handler", "echo")); err != nil {
		return nil, err
	}
	return &proto.EchoResponse{Message: req.Message}, nil
}

func main() {
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext -d '{\"message\":\"hello\"}' localhost:9494 EchoService/Echo")
}

// runTest performs a real Echo call and a health check; fail exits non-zero.
func runTest() {
	ctx := context.Background()

	conn, err := grpc.NewClient(appAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("connect %s: %v", appAddr, err)
	}
	defer conn.Close()

	// The Echo round-trip: outgoing `x-app` metadata for the handler,
	// response headers captured via grpc.Header.
	callCtx := metadata.AppendToOutgoingContext(ctx, "x-app", "go-spring")
	var header metadata.MD
	resp, err := proto.NewEchoServiceClient(conn).Echo(callCtx, &proto.EchoRequest{Message: "Hello, gRPC!"}, grpc.Header(&header))
	if err != nil {
		smoke.Fail("call Echo: %v", err)
	}
	if resp.Message != "Hello, gRPC!" {
		smoke.Fail("unexpected echo body: got %q", resp.Message)
	}
	if got := header.Get("x-handler"); len(got) == 0 || got[0] != "echo" {
		smoke.Fail("missing/incorrect x-handler header: got %v", got)
	}
	fmt.Println("Response from server:", resp.Message)

	// Without `x-app` the handler rejects the call.
	_, err = proto.NewEchoServiceClient(conn).Echo(ctx, &proto.EchoRequest{Message: "no metadata"})
	if err == nil {
		smoke.Fail("Echo without x-app metadata should fail")
	}

	// The application-mounted grpc_health_v1 service reports SERVING.
	healthResp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		smoke.Fail("health check: %v", err)
	}
	if healthResp.Status != healthpb.HealthCheckResponse_SERVING {
		smoke.Fail("unexpected health status: got %v", healthResp.Status)
	}
	fmt.Println("Health status:", healthResp.Status)
}

const appAddr = "127.0.0.1:9494"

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
