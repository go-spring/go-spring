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

package starters

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	pingService = "conformance.Ping"
	pingMethod  = "/" + pingService + "/Ping"
)

// pingServer is the smallest possible registered service: enough to prove the
// server is really serving on the expected address without pulling in a code
// generator.
type pingServer interface {
	Ping(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

type pingImpl struct{ reply string }

func (p pingImpl) Ping(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String(p.reply), nil
}

var pingDesc = grpc.ServiceDesc{
	ServiceName: pingService,
	HandlerType: (*pingServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Ping",
		Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			req := new(wrapperspb.StringValue)
			if err := dec(req); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return srv.(pingServer).Ping(ctx, req)
			}
			return interceptor(ctx, req, &grpc.UnaryServerInfo{Server: srv, FullMethod: pingMethod},
				func(ctx context.Context, req any) (any, error) {
					return srv.(pingServer).Ping(ctx, req.(*wrapperspb.StringValue))
				})
		},
	}},
	Metadata: "ping.proto",
}

// TestGoZeroZRPCNativeConfigOwnsEndpoint pins the zrpc side of the contract:
// ListenOn/Health come from the native file (Health: false really disables the
// health service), and the entry's addr owns the listener.
func TestGoZeroZRPCNativeConfigOwnsEndpoint(t *testing.T) {
	fileAddr := freeAddr(t)
	entryAddr := freeAddr(t)

	cfg := filepath.Join(t.TempDir(), "server.yaml")
	body := fmt.Sprintf("Name: conformance\nMode: dev\nListenOn: %s\nTimeout: 2000\nHealth: false\n", fileAddr)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", entryAddr)
		app.Property("spring.go-zero-zrpc.config-file", cfg)
		app.Provide(func() StarterGoZeroZRPC.RegisterFunc {
			return func(_ string, s *grpc.Server) error {
				s.RegisterService(&pingDesc, pingImpl{reply: "served"})
				return nil
			}
		})
	}).RunTest(t, func(*serverSet) {
		conn := dialGRPC(t, entryAddr)
		defer func() { _ = conn.Close() }()
		if got := callPing(t, conn); got != "served" {
			t.Fatalf("Ping = %q, want served", got)
		}

		// Health: false is a native field from the file; disabling it removes
		// the health service zrpc would otherwise register.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
		if status.Code(err) != codes.Unimplemented {
			t.Fatalf("health check = %v, want codes.Unimplemented from Health: false", err)
		}

		assertNotListening(t, fileAddr)
	})
}

// TestGoZeroZRPCRegisterFuncSelection pins the explicit register-func key on
// the gRPC side: only the named RegisterFunc runs.
func TestGoZeroZRPCRegisterFuncSelection(t *testing.T) {
	addr := freeAddr(t)
	var one, two atomic.Bool

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.go-zero-zrpc.addr", addr)
		app.Property("spring.go-zero-zrpc.register-func", "one")
		app.Provide(func() StarterGoZeroZRPC.RegisterFunc {
			return func(_ string, s *grpc.Server) error {
				one.Store(true)
				s.RegisterService(&pingDesc, pingImpl{reply: "one"})
				return nil
			}
		}).Name("one")
		app.Provide(func() StarterGoZeroZRPC.RegisterFunc {
			return func(_ string, _ *grpc.Server) error {
				two.Store(true)
				return nil
			}
		}).Name("two")
	}).RunTest(t, func(*serverSet) {
		conn := dialGRPC(t, addr)
		defer func() { _ = conn.Close() }()
		if got := callPing(t, conn); got != "one" {
			t.Fatalf("Ping = %q, want one", got)
		}
		if !one.Load() {
			t.Fatal("the selected RegisterFunc (one) did not run")
		}
		if two.Load() {
			t.Fatal("the unselected RegisterFunc (two) ran")
		}
	})
}

func dialGRPC(t *testing.T, addr string) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	return conn
}

// callPing retries until the server's register callback has run and the
// listener is serving; zrpc binds inside Start.
func callPing(t *testing.T, conn *grpc.ClientConn) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		resp := new(wrapperspb.StringValue)
		lastErr = conn.Invoke(ctx, pingMethod, wrapperspb.String("ping"), resp)
		cancel()
		if lastErr == nil {
			return resp.GetValue()
		}
		if time.Now().After(deadline) {
			t.Fatalf("Ping never succeeded: %v", lastErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
