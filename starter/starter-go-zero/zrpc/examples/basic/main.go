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

// Command example is the go-zero/zrpc example: one configured server. The
// Server bean contributes a gRPC unary interceptor plus a native server
// option and registers the service. The app self-asserts over real gRPC calls
// and exits non-zero on failure.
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
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })

	// The native config file owns RpcServerConf (name, timeout, health); the
	// Server bean contributes the native gRPC options — a unary interceptor
	// and a message-size limit — and registers the service. Its constructor
	// injects the handler bean.
	gs.Provide(func(g *Greeter) StarterGoZeroZRPC.Server { return &apiServer{g: g} }).Name("go-zero-zrpc")
}

// apiServer registers this example's service on a server built by NewInstance,
// which it hands a unary interceptor and a message-size limit. zrpc builds the
// *grpc.Server when the server starts, so the registration is a
// ServiceRegistrar handed to NewInstance, not code that runs here.
type apiServer struct {
	g *Greeter
}

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	register := func(_ string, s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
		return nil
	}
	return StarterGoZeroZRPC.NewInstance(config, nil, register,
		grpc.ChainUnaryInterceptor(instanceInterceptor("api")),
		grpc.MaxRecvMsgSize(4<<20),
	)
}

// Greeter is the bean the Server bean injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

// instanceInterceptor labels every response with the server's name.
func instanceInterceptor(instance string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if err := grpc.SetHeader(ctx, metadata.Pairs("x-instance", instance)); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

// The example declares its service by hand instead of generating it with
// goctl, so the example needs no protoc step. The shape is the one generated
// code uses: a grpc.ServiceDesc plus a method handler that decodes the
// request, calls the interceptor and then the service.
const (
	greeterServiceName = "example.v1.Greeter"
	greeterMethod      = "/" + greeterServiceName + "/Greet"
)

type greeterServer interface {
	Greet(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

type greetingService struct {
	greeter *Greeter
}

// Greet returns the greeting, or a gRPC status error: the native way a
// business failure reaches the caller. An empty name is a bad request, the
// literal "refuse" is a business refusal.
func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	switch req.GetValue() {
	case "":
		return nil, status.Error(codes.InvalidArgument, "name is required")
	case "refuse":
		return nil, status.Error(codes.FailedPrecondition, "greeting refused")
	}
	return wrapperspb.String(s.greeter.greet(req.GetValue())), nil
}

var greeterServiceDesc = grpc.ServiceDesc{
	ServiceName: greeterServiceName,
	HandlerType: (*greeterServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "Greet", Handler: greetHandler},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "example.proto",
}

func greetHandler(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	req := new(wrapperspb.StringValue)
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(greeterServer).Greet(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: greeterMethod}
	handler := func(ctx context.Context, req any) (any, error) {
		return srv.(greeterServer).Greet(ctx, req.(*wrapperspb.StringValue))
	}
	return interceptor(ctx, req, info, handler)
}

func main() {
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
		fmt.Println("SMOKE OK")
	}, "grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check")
}

// runTest drives the server on 8081. fail exits non-zero.
func runTest() {
	conn := dial("127.0.0.1:8081")
	defer func() { _ = conn.Close() }()

	// The Server bean installed the unary interceptor, which stamps x-instance
	// on every reply.
	got, md := callGreet(conn, "world")
	fmt.Printf("Response: %s (x-instance=%s)\n", got.GetValue(), md.Get("x-instance"))
	if got.GetValue() != "Hi, world" {
		smoke.Fail("unexpected greeting: got %q", got.GetValue())
	}
	if v := md.Get("x-instance"); len(v) != 1 || v[0] != "api" {
		smoke.Fail("got x-instance %v, want api", v)
	}

	// The native health service is on because the config file sets Health.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	healthResp, err := grpc_health_v1.NewHealthClient(conn).Check(ctx, &grpc_health_v1.HealthCheckRequest{})
	if err != nil {
		smoke.Fail("health check: %v", err)
	}
	fmt.Println("Health status:", healthResp.Status)
	if healthResp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		smoke.Fail("unexpected health status: got %v", healthResp.Status)
	}

	// Business errors travel as gRPC status codes.
	if _, err := callGreetErr(conn, ""); status.Code(err) != codes.InvalidArgument {
		smoke.Fail("empty name: got %v, want codes.InvalidArgument", err)
	}
	if _, err := callGreetErr(conn, "refuse"); status.Code(err) != codes.FailedPrecondition {
		smoke.Fail("refuse: got %v, want codes.FailedPrecondition", err)
	}
	fmt.Println("business errors arrived as gRPC status codes")
}

func dial(addr string) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", addr, err)
	}
	return conn
}

func callGreet(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, metadata.MD) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var md metadata.MD
	resp := new(wrapperspb.StringValue)
	if err := conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp, grpc.Header(&md)); err != nil {
		smoke.Fail("call %s: %v", greeterMethod, err)
	}
	return resp, md
}

func callGreetErr(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp := new(wrapperspb.StringValue)
	return resp, conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp)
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
