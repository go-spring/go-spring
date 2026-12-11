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

// Command example is the go-zero/zrpc example: two configured instances,
// both assembled through the Driver bean their ${driver} key names. zrpc has
// no service-registration handle, so the Driver is the REPLACE shape: it
// builds the server with its register callback in hand. The app self-asserts
// against both instances over real gRPC calls and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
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
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} }).Caller(1)
	// The Driver is a bean whose constructor takes the handler bean; the
	// service it registers renders the injected Greeter.
	gs.Provide(func(g *Greeter) StarterGoZeroZRPC.Driver {
		return apiDriver{greeter: g}
	}).Name("apiDriver").Caller(1)
}

// Greeter is the bean the Driver injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

// apiDriver is the REPLACE shape: it tunes the native RpcServerConf, builds
// the server with the register callback, and adds a native unary interceptor
// and a native gRPC server option before the starter starts it.
type apiDriver struct {
	greeter *Greeter
}

func (d apiDriver) CreateServer(_ context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	conf := c.RpcServerConf()
	// The starter binds only addr, name and driver; these two native settings
	// are the example's own. Health is off when the struct keeps go-zero's
	// zero value, so it is set explicitly here.
	conf.Health = true
	conf.Timeout = 2000

	svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.greeter})
	})
	// Native extension points, after construction and before Start: a unary
	// interceptor that stamps the instance name into the response header (so
	// the test can tell the two instances apart) and a gRPC server option.
	svr.AddUnaryInterceptors(instanceInterceptor(name))
	svr.AddOptions(grpc.MaxRecvMsgSize(4 << 20))
	return StarterGoZeroZRPC.NewServer(c, svr), nil
}

// instanceInterceptor labels every response with the instance the Driver was
// asked to build.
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
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check")
}

// runTest calls both instances: api on 8081 and admin on 8082. fail exits
// non-zero.
func runTest() {
	api := dial("127.0.0.1:8081")
	defer func() { _ = api.Close() }()
	admin := dial("127.0.0.1:8082")
	defer func() { _ = admin.Close() }()

	// Two instances, one Driver: the interceptor reads the instance name the
	// Driver was given and stamps it on the reply.
	for _, tc := range []struct {
		conn     *grpc.ClientConn
		instance string
	}{
		{api, "api"},
		{admin, "admin"},
	} {
		got, md := callGreet(tc.conn, "world")
		fmt.Printf("Response from %s: %s (x-instance=%s)\n", tc.instance, got.GetValue(), md.Get("x-instance"))
		if got.GetValue() != "Hi, world" {
			fail("unexpected greeting from %s: got %q", tc.instance, got.GetValue())
		}
		if v := md.Get("x-instance"); len(v) != 1 || v[0] != tc.instance {
			fail("instance %s: got x-instance %v", tc.instance, v)
		}
	}

	// The native health service is on because the Driver set conf.Health.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	healthResp, err := grpc_health_v1.NewHealthClient(api).Check(ctx, &grpc_health_v1.HealthCheckRequest{})
	if err != nil {
		fail("health check: %v", err)
	}
	fmt.Println("Health status from api:", healthResp.Status)
	if healthResp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		fail("unexpected health status: got %v", healthResp.Status)
	}

	// Business errors travel as gRPC status codes.
	if _, err := callGreetErr(api, ""); status.Code(err) != codes.InvalidArgument {
		fail("empty name: got %v, want codes.InvalidArgument", err)
	}
	if _, err := callGreetErr(admin, "refuse"); status.Code(err) != codes.FailedPrecondition {
		fail("refuse: got %v, want codes.FailedPrecondition", err)
	}
	fmt.Println("business errors arrived as gRPC status codes")
}

func dial(addr string) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	return conn
}

func callGreet(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, metadata.MD) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var md metadata.MD
	resp := new(wrapperspb.StringValue)
	if err := conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp, grpc.Header(&md)); err != nil {
		fail("call %s: %v", greeterMethod, err)
	}
	return resp, md
}

func callGreetErr(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp := new(wrapperspb.StringValue)
	return resp, conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp)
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
