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

// Command example is the basic kratos gRPC example: one configured server and
// one RegisterFunc that registers a hand-written unary service. The handler
// bean is injected, so the example shows the bean graph reaching the native
// server through the starter. The app self-asserts over a real gRPC call and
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
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const addr = "127.0.0.1:18101"

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} }).Caller(1)

	// The RegisterFunc is required: without it the configured entry fails at
	// dependency resolution. It receives the live starter Server and registers
	// on the native kratos gRPC server through s.GRPC().
	gs.Provide(func(g *Greeter) StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().RegisterService(&greeterServiceDesc, &greetingService{greeter: g})
			return nil
		}
	}).Name("apiRegister").Caller(1)
}

// Greeter is the bean the RegisterFunc injects.
type Greeter struct{ prefix string }

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

const (
	serviceName = "basic.Greeter"
	method      = "/" + serviceName + "/Greet"
)

type greeterServer interface {
	Greet(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

type greetingService struct{ greeter *Greeter }

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	if req.GetValue() == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	return wrapperspb.String(s.greeter.greet(req.GetValue())), nil
}

// greeterServiceDesc is declared by hand so the example needs no protoc step.
var greeterServiceDesc = grpc.ServiceDesc{
	ServiceName: serviceName,
	HandlerType: (*greeterServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Greet",
		Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			in := new(wrapperspb.StringValue)
			if err := dec(in); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return srv.(greeterServer).Greet(ctx, in)
			}
			info := &grpc.UnaryServerInfo{Server: srv, FullMethod: method}
			handler := func(ctx context.Context, req any) (any, error) {
				return srv.(greeterServer).Greet(ctx, req.(*wrapperspb.StringValue))
			}
			return interceptor(ctx, in, info, handler)
		},
	}},
	Metadata: "basic.proto",
}

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18101 basic.Greeter/Greet")
}

func runTest() {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, method, wrapperspb.String("world"), resp)
		cancel()
		if err == nil || time.Since(start) > 8*time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		fail("call %s: %v", method, err)
	}
	if got, want := resp.GetValue(), "Hello, world"; got != want {
		fail("greeting: got %q want %q", got, want)
	}
	fmt.Println("greeting:", resp.GetValue())

	// Business failures travel as native gRPC status codes.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = conn.Invoke(ctx, method, wrapperspb.String(""), new(wrapperspb.StringValue))
	if status.Code(err) != codes.InvalidArgument {
		fail("empty name: got %v, want codes.InvalidArgument", err)
	}
	fmt.Println("empty name arrived as codes.InvalidArgument")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to this source file's directory so relative
// config loading works from any cwd.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
