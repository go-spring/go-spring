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

// Command example is starter-grpc-server's example: the application exports
// the server itself and registers its services through the ServiceRegister
// it passes to StarterGRPCServer.NewServer. The component ships no
// interceptor and no health service, so the unary interceptor and the
// grpc_health_v1 service below are the application's own. The app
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
	StarterGRPCServer "go-spring.org/starter-grpc-server"
	"go-spring.org/starter-grpc-server/example/idl/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

func init() {
	// The component registers nothing; the application exports the server
	// bean and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.grpc.server.addr"))
}

// NewServer builds the server from ${spring.grpc.server}, installs the
// application's interceptor and registers its services.
func NewServer(cfg StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	return StarterGRPCServer.NewServer(cfg, registerServices, grpc.ChainUnaryInterceptor(loggingInterceptor))
}

// registerServices owns the server: the health service probes query, then
// the business service.
func registerServices(svr *grpc.Server) {
	hs := health.NewServer()
	healthpb.RegisterHealthServer(svr, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	proto.RegisterEchoServiceServer(svr, &Controller{})
}

// Controller implements the EchoService. Echo returns the request message
// unchanged and attaches a response header (`x-handler=echo`) so the client
// can read handler-side metadata.
type Controller struct {
	proto.UnimplementedEchoServiceServer
}

// Echo returns the request message unchanged.
func (c *Controller) Echo(ctx context.Context, req *proto.EchoRequest) (*proto.EchoResponse, error) {
	if err := grpc.SetHeader(ctx, metadata.Pairs("x-handler", "echo")); err != nil {
		return nil, err
	}
	return &proto.EchoResponse{Message: req.Message}, nil
}

// loggingInterceptor is the application's own grpc.UnaryServerInterceptor: on
// the Echo service it requires the `x-app` metadata and rejects the call
// otherwise; other services (the health check) pass through.
func loggingInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if info.FullMethod != "/EchoService/Echo" {
		return handler(ctx, req)
	}
	app := ""
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-app"); len(v) > 0 {
			app = v[0]
		}
	}
	if app == "" {
		return nil, fmt.Errorf("missing x-app metadata on %s", info.FullMethod)
	}
	fmt.Printf("gRPC call %s from %s\n", info.FullMethod, app)
	return handler(ctx, req)
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext -d '{\"message\":\"hello\"}' localhost:9494 EchoService/Echo")
}

// runTest performs a real Echo call and a health check; fail exits non-zero.
func runTest() {
	ctx := context.Background()

	conn, err := grpc.NewClient(appAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("connect %s: %v", appAddr, err)
	}
	defer conn.Close()

	// The Echo round-trip: outgoing `x-app` metadata for the interceptor,
	// response headers captured via grpc.Header.
	callCtx := metadata.AppendToOutgoingContext(ctx, "x-app", "go-spring")
	var header metadata.MD
	resp, err := proto.NewEchoServiceClient(conn).Echo(callCtx, &proto.EchoRequest{Message: "Hello, gRPC!"}, grpc.Header(&header))
	if err != nil {
		fail("call Echo: %v", err)
	}
	if resp.Message != "Hello, gRPC!" {
		fail("unexpected echo body: got %q", resp.Message)
	}
	if got := header.Get("x-handler"); len(got) == 0 || got[0] != "echo" {
		fail("missing/incorrect x-handler header: got %v", got)
	}
	fmt.Println("Response from server:", resp.Message)

	// Without `x-app` the application interceptor rejects the call.
	_, err = proto.NewEchoServiceClient(conn).Echo(ctx, &proto.EchoRequest{Message: "no metadata"})
	if err == nil {
		fail("Echo without x-app metadata should fail")
	}

	// The application-mounted grpc_health_v1 service reports SERVING.
	healthResp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		fail("health check: %v", err)
	}
	if healthResp.Status != healthpb.HealthCheckResponse_SERVING {
		fail("unexpected health status: got %v", healthResp.Status)
	}
	fmt.Println("Health status:", healthResp.Status)
}

const appAddr = "127.0.0.1:9494"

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
