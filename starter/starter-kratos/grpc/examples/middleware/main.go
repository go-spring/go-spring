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

// Command example shows the two kratos extension points together. Two entries
// select their own named RegisterFunc beans, each installing a native kratos
// middleware on its transport server with Use. An OptionsFunc contributes a
// native kratos.Option (a kratos.Registrar), which is the process-wide seam.
// The app self-asserts both the per-instance middleware and the registration.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/registry"
	ktransport "github.com/go-kratos/kratos/v2/transport"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	apiAddr   = "127.0.0.1:18111"
	adminAddr = "127.0.0.1:18112"
)

func init() {
	// A shared recorder stands in for a real registry: OptionsFunc returns it as
	// a native kratos.Option, so both kratos.Apps register into it on start.
	gs.Provide(func() *recorder {
		recorderBean = &recorder{}
		return recorderBean
	}).Caller(1)
	gs.Provide(func(rec *recorder) StarterKratosGRPC.OptionsFunc {
		return func(StarterKratosGRPC.Config) ([]kratos.Option, error) {
			return []kratos.Option{kratos.Registrar(rec)}, nil
		}
	}).Caller(1)

	gs.Provide(func() StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().Use("/*", stamp("api"))
			s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "api"})
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().Use("/*", stamp("admin"))
			s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "admin"})
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

// stamp is a native kratos middleware: it writes the instance tag onto the
// reply header through the transport carried on the context.
func stamp(tag string) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if tr, ok := ktransport.FromServerContext(ctx); ok {
				tr.ReplyHeader().Set("x-instance", tag)
			}
			return next(ctx, req)
		}
	}
}

// recorderBean is the recorder the bean constructor publishes for the
// self-test; the container owns the instance.
var recorderBean *recorder

// recorder is an in-memory registry.Registrar that records registrations so the
// self-test can observe that the OptionsFunc was wired into both apps.
type recorder struct {
	mu       sync.Mutex
	names    []string
	endpoint map[string][]string
}

func (r *recorder) Register(_ context.Context, si *registry.ServiceInstance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.endpoint == nil {
		r.endpoint = map[string][]string{}
	}
	r.names = append(r.names, si.Name)
	r.endpoint[si.Name] = si.Endpoints
	return nil
}

func (r *recorder) Deregister(context.Context, *registry.ServiceInstance) error { return nil }

func (r *recorder) snapshot() ([]string, map[string][]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.names...), r.endpoint
}

// tagService is a hand-written unary service answering with its tag.
type tagService interface{ Tag() string }

type tagImpl struct{ tag string }

func (t tagImpl) Tag() string { return t.tag }

var tagServiceDesc = grpc.ServiceDesc{
	ServiceName: "middleware.Tag",
	HandlerType: (*tagService)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Get",
		Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			in := new(wrapperspb.StringValue)
			if err := dec(in); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return wrapperspb.String(srv.(tagService).Tag()), nil
			}
			info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/middleware.Tag/Get"}
			handler := func(ctx context.Context, req any) (any, error) {
				return wrapperspb.String(srv.(tagService).Tag()), nil
			}
			return interceptor(ctx, in, info, handler)
		},
	}},
	Metadata: "middleware_tag.proto",
}

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "grpcurl -plaintext -d '{}' 127.0.0.1:18111 middleware.Tag/Get ; grpcurl -plaintext -d '{}' 127.0.0.1:18112 middleware.Tag/Get")
}

func runTest() {
	assertTag(apiAddr, "api")
	assertTag(adminAddr, "admin")

	// The OptionsFunc was applied by both kratos.Apps: the recorder saw both
	// configured names. Registration happens after each server starts, so give
	// it a bounded wait.
	var names []string
	for start := time.Now(); ; {
		var eps map[string][]string
		names, eps = recorderBean.snapshot()
		if len(names) >= 2 && len(eps["kratos-grpc-middleware-api"]) > 0 && len(eps["kratos-grpc-middleware-admin"]) > 0 {
			break
		}
		if time.Since(start) > 8*time.Second {
			fail("registrar saw names %v endpoints %v, want both configured names", names, eps)
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("registrar recorded:", names)

	fmt.Println("SMOKE OK")
}

func assertTag(addr, want string) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	var md metadata.MD
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, "/middleware.Tag/Get", &wrapperspb.StringValue{}, resp, grpc.Header(&md))
		cancel()
		if err == nil || time.Since(start) > 8*time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		fail("call %s: %v", addr, err)
	}
	if got := resp.GetValue(); got != want {
		fail("%s answered %q, want %q (wrong RegisterFunc bean selected)", addr, got, want)
	}
	if got := md.Get("x-instance"); len(got) != 1 || got[0] != want {
		fail("%s x-instance = %v, want %s (native middleware did not run)", addr, got, want)
	}
	fmt.Printf("%s -> %s (x-instance=%s)\n", addr, want, want)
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
