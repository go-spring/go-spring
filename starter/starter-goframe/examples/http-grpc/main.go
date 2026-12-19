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

// Command example runs GoFrame HTTP and gRPC servers together in one Go-Spring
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

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	httpAddr = "127.0.0.1:18080"
	grpcAddr = "127.0.0.1:18001"
)

func init() {
	// One shared business bean injected into both HTTP and gRPC servers.
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })

	// One Server bean per family, each named after its entry (spring.goframe-http.api
	// and spring.goframe-grpc.api).
	gs.Provide(func(g *Greeter) StarterGoFrameHTTP.Server { return &httpServer{g} }).Name("api")

	gs.Provide(func(g *Greeter) StarterGoFrameGRPC.Server { return &grpcServer{g} }).Name("api")
}

// httpServer mounts this example's routes on a server built by NewInstance.
type httpServer struct {
	g *Greeter
}

func (s *httpServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config,
	runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	instance, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/greet", func(r *ghttp.Request) {
			r.Response.WriteJson(map[string]any{
				"message": s.g.Greet(r.Get("name").String()),
				"count":   s.g.Count(),
			})
		})
		group.GET("/stats", func(r *ghttp.Request) {
			r.Response.WriteJson(map[string]any{
				"count": s.g.Count(),
			})
		})
	})
	return instance, nil
}

// grpcServer registers this example's service on a server built by NewInstance,
// on the same shared Greeter.
type grpcServer struct {
	g *Greeter
}

func (s *grpcServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config,
	runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	instance, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.GRPC.RegisterService(&greeterServiceDesc, &greetingService{greeter: s.g})
	return instance, nil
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
	}, "curl 'http://127.0.0.1:18080/greet?name=world' && grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18001 basic.Greeter/Greet")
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
