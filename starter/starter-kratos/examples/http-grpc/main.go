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

// Command example runs kratos HTTP and gRPC servers together in one Go-Spring
// process, sharing a single Greeter bean across both protocols. The app
// self-asserts with real HTTP and gRPC clients and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	httpAddr = "127.0.0.1:18201"
	grpcAddr = "127.0.0.1:18101"
)

func init() {
	// One shared business bean injected into both servers.
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })

	// One Server bean per family, each named after its own entry: both entries
	// are "api" under different key families, and the bean types tell them apart.
	gs.Provide(func(g *Greeter) StarterKratosHTTP.Server { return &httpServer{g} }).Name("api")

	gs.Provide(func(g *Greeter) StarterKratosGRPC.Server { return &grpcServer{g} }).Name("api")
}

// httpServer mounts this example's HTTP routes on a server built by NewInstance.
type httpServer struct {
	g *Greeter
}

func (d *httpServer) Build(ctx context.Context, _ string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	r := s.HTTP.Route("/")
	r.GET("/greet", func(ctx khttp.Context) error {
		return ctx.JSON(http.StatusOK, map[string]any{
			"message": d.g.Greet(ctx.Query().Get("name")),
			"count":   d.g.Count(),
		})
	})
	r.GET("/stats", func(ctx khttp.Context) error {
		return ctx.JSON(http.StatusOK, map[string]any{
			"count": d.g.Count(),
		})
	})
	return s, nil
}

// grpcServer registers this example's gRPC service on a server built by
// NewInstance, on the same shared Greeter.
type grpcServer struct {
	g *Greeter
}

func (d *grpcServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.GRPC.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
	return s, nil
}

// Greeter is the shared singleton bean served by both HTTP and gRPC.
type Greeter struct {
	prefix string
	count  atomic.Int64
}

func (g *Greeter) Greet(name string) string {
	g.count.Add(1)
	return g.prefix + ", " + name
}

func (g *Greeter) Count() int64 { return g.count.Load() }

const (
	serviceName = "basic.Greeter"
	method      = "/" + serviceName + "/Greet"
)

type greeterServer interface {
	Greet(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

type greetingService struct{ greeter *Greeter }

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String(s.greeter.Greet(req.GetValue())), nil
}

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
	smoke.Main(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl 'http://127.0.0.1:18201/greet?name=world' && grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18101 basic.Greeter/Greet")
}

func runTest() {
	smoke.WaitReady("http://"+httpAddr, 8*time.Second)

	// 1. Call HTTP endpoint.
	httpBody := getJSON("/greet?name=http")
	fmt.Println("HTTP /greet:", httpBody)
	if httpBody["message"] != "Hello, http" {
		smoke.Fail("unexpected HTTP greeting: got %q", httpBody["message"])
	}

	// 2. Call gRPC endpoint.
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", grpcAddr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, method, wrapperspb.String("grpc"), resp)
		cancel()
		if err == nil || time.Since(start) > 8*time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		smoke.Fail("call %s: %v", method, err)
	}
	fmt.Println("gRPC Greet:", resp.GetValue())
	if resp.GetValue() != "Hello, grpc" {
		smoke.Fail("unexpected gRPC greeting: got %q", resp.GetValue())
	}

	// 3. Verify both protocols hit the same Greeter singleton (count == 2).
	statsBody := getJSON("/stats")
	fmt.Println("HTTP /stats:", statsBody)
	if statsBody["count"] != float64(2) {
		smoke.Fail("expected shared count 2, got %v", statsBody["count"])
	}
}

// getJSON fetches httpAddr+path and decodes its JSON body; a wrong status or
// a body that is not JSON ends the process.
func getJSON(path string) map[string]any {
	var v map[string]any
	smoke.Get("http://" + httpAddr + path).AssertStatus(http.StatusOK).JSON(&v)
	return v
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
