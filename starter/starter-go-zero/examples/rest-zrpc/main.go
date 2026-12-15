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

// Command example runs go-zero REST and zRPC servers together in one Go-Spring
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

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	// One shared business bean injected into both REST and zRPC servers.
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })

	gs.Provide(func(g *Greeter) StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			s.AddRoute(rest.Route{
				Method: http.MethodGet,
				Path:   "/greet",
				Handler: func(w http.ResponseWriter, r *http.Request) {
					httpx.OkJson(w, map[string]any{
						"message": g.Greet(r.URL.Query().Get("name")),
						"count":   g.Count(),
					})
				},
			})
			s.AddRoute(rest.Route{
				Method: http.MethodGet,
				Path:   "/stats",
				Handler: func(w http.ResponseWriter, _ *http.Request) {
					httpx.OkJson(w, map[string]any{
						"count": g.Count(),
					})
				},
			})
			return nil
		}
	})

	gs.Provide(func(g *Greeter) StarterGoZeroZRPC.RegisterFunc {
		return func(_ string, s *grpc.Server) error {
			s.RegisterService(&greeterServiceDesc, &greetingService{greeter: g})
			return nil
		}
	})
}

// Greeter is the shared singleton bean served by both REST and zRPC.
type Greeter struct {
	prefix string
	count  atomic.Int64
}

func (g *Greeter) Greet(name string) string {
	g.count.Add(1)
	return g.prefix + ", " + name
}

func (g *Greeter) Count() int64 {
	return g.count.Load()
}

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

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String(s.greeter.Greet(req.GetValue())), nil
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
		fmt.Println("SMOKE OK")
	}, "curl 'http://127.0.0.1:8888/greet?name=world' && grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check")
}

func runTest() {
	// 1. Call REST endpoint.
	restBody := getJSON("http://127.0.0.1:8888/greet?name=rest", http.StatusOK)
	fmt.Println("REST /greet:", restBody)
	if restBody["message"] != "Hi, rest" {
		fail("unexpected REST greeting: got %q", restBody["message"])
	}

	// 2. Call zRPC endpoint + health check.
	conn, err := grpc.NewClient("127.0.0.1:8081", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial zrpc: %v", err)
	}
	defer func() { _ = conn.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	resp := new(wrapperspb.StringValue)
	if err := conn.Invoke(ctx, greeterMethod, wrapperspb.String("zrpc"), resp); err != nil {
		fail("call %s: %v", greeterMethod, err)
	}
	fmt.Println("zRPC Greet:", resp.GetValue())
	if resp.GetValue() != "Hi, zrpc" {
		fail("unexpected zRPC greeting: got %q", resp.GetValue())
	}

	healthResp, err := grpc_health_v1.NewHealthClient(conn).Check(ctx, &grpc_health_v1.HealthCheckRequest{})
	if err != nil {
		fail("zrpc health check: %v", err)
	}
	if healthResp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		fail("unexpected health status: got %v", healthResp.Status)
	}

	// 3. Verify both protocols hit the same Greeter singleton (count == 2).
	statsBody := getJSON("http://127.0.0.1:8888/stats", http.StatusOK)
	fmt.Println("REST /stats:", statsBody)
	if statsBody["count"] != float64(2) {
		fail("expected shared count 2, got %v", statsBody["count"])
	}
}

func getJSON(url string, wantStatus int) map[string]any {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != wantStatus {
		fail("request %s: got status %d want %d (%s)", url, resp.StatusCode, wantStatus, body)
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		fail("request %s: invalid JSON %q: %v", url, body, err)
	}
	return v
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
}
