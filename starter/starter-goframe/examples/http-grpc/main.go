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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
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

	gs.Provide(func(g *Greeter) StarterGoFrameHTTP.RegisterFunc {
		return func(_ string, s *StarterGoFrameHTTP.Server) error {
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.GET("/greet", func(r *ghttp.Request) {
					r.Response.WriteJson(map[string]any{
						"message": g.Greet(r.Get("name").String()),
						"count":   g.Count(),
					})
				})
				group.GET("/stats", func(r *ghttp.Request) {
					r.Response.WriteJson(map[string]any{
						"count": g.Count(),
					})
				})
			})
			return nil
		}
	})

	gs.Provide(func(g *Greeter) StarterGoFrameGRPC.RegisterFunc {
		return func(_ string, s *StarterGoFrameGRPC.Server) error {
			s.GRPC().RegisterService(&greeterServiceDesc, &greetingService{greeter: g})
			return nil
		}
	})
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
	gs.RunSmoke(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl 'http://127.0.0.1:18080/greet?name=world' && grpcurl -plaintext -d '{\"value\":\"world\"}' 127.0.0.1:18001 basic.Greeter/Greet")
}

func runTest() {
	// 1. Call HTTP endpoint.
	httpBody := getJSON("/greet?name=http")
	fmt.Println("HTTP /greet:", httpBody)
	if httpBody["message"] != "Hello, http" {
		fail("unexpected HTTP greeting: got %q", httpBody["message"])
	}

	// 2. Call gRPC endpoint.
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", grpcAddr, err)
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
		fail("call %s: %v", method, err)
	}
	fmt.Println("gRPC Greet:", resp.GetValue())
	if resp.GetValue() != "Hello, grpc" {
		fail("unexpected gRPC greeting: got %q", resp.GetValue())
	}

	// 3. Verify both protocols hit the same Greeter singleton (count == 2).
	statsBody := getJSON("/stats")
	fmt.Println("HTTP /stats:", statsBody)
	if statsBody["count"] != float64(2) {
		fail("expected shared count 2, got %v", statsBody["count"])
	}
}

func getJSON(path string) map[string]any {
	for start := time.Now(); ; {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+httpAddr+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				fail("GET %s: status %d (%s)", path, resp.StatusCode, b)
			}
			var v map[string]any
			if err := json.Unmarshal(b, &v); err != nil {
				fail("GET %s: invalid JSON %q: %v", path, b, err)
			}
			return v
		}
		if time.Since(start) > 8*time.Second {
			fail("GET %s: %v", path, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
