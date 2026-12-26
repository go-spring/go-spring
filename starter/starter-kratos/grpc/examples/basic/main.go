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
// one Server bean that registers a hand-written unary service. The handler
// bean is injected, so the example shows the bean graph reaching the native
// server through the starter. The app self-asserts over a real gRPC call and
// exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.kratos-grpc.api).
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })
	gs.Provide(func(g *Greeter) StarterKratosGRPC.Server { return &apiServer{g} }).Name("api")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct {
	g *Greeter
}

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.GRPC.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
	return s, nil
}

// Greeter is the bean the Server injects.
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
	smoke.Run(runTest, "grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18101 basic.Greeter/Greet")
}

// The parameter is what the self-test is given: the address the
// spring.kratos-grpc.api entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.kratos-grpc.api.addr}"`
}) {
	conn, err := grpc.NewClient(ts.Addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", ts.Addr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	smoke.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := conn.Invoke(ctx, method, wrapperspb.String("world"), resp)
		cancel()
		return err
	}, 8*time.Second, "call "+method)
	if got, want := resp.GetValue(), "Hello, world"; got != want {
		smoke.Fail("greeting: got %q want %q", got, want)
	}
	fmt.Println("greeting:", resp.GetValue())

	// Business failures travel as native gRPC status codes.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = conn.Invoke(ctx, method, wrapperspb.String(""), new(wrapperspb.StringValue))
	if status.Code(err) != codes.InvalidArgument {
		smoke.Fail("empty name: got %v, want codes.InvalidArgument", err)
	}
	fmt.Println("empty name arrived as codes.InvalidArgument")

}
