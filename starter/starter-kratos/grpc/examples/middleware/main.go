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

// Command example shows the two kratos extension points together. Two entries,
// each served by its own Server bean, install a native kratos middleware on
// their transport server with Use. Each Server bean contributes the native
// kratos.Option (a kratos.Registrar), which is the process-wide seam. The app
// self-asserts both the per-instance middleware and the registration.
package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/registry"
	ktransport "github.com/go-kratos/kratos/v2/transport"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	// A shared recorder stands in for a real registry: each Server hands it to NewInstance as
	// a native kratos.Option, so both kratos.Apps register into it on start.
	gs.Provide(func() *recorder { return &recorder{} })
	gs.Provide(func(rec *recorder) StarterKratosGRPC.Server { return &apiServer{rec} }).Name("api")
	gs.Provide(func(rec *recorder) StarterKratosGRPC.Server { return &adminServer{rec} }).Name("admin")
}

// Two Server beans, one per instance: each builds the server through NewInstance
// with the native kratos.Option a registrar is, then installs its own
// middleware and registers its own service. The instance name is opaque to a
// Server bean, so the tag difference is two beans, named after their entries.
type apiServer struct{ rec *recorder }

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config, kratos.Registrar(d.rec))
	if err != nil {
		return nil, err
	}
	s.GRPC.Use("/*", stamp("api"))
	s.GRPC.RegisterService(&tagServiceDesc, tagImpl{tag: "api"})
	return s, nil
}

type adminServer struct{ rec *recorder }

func (d *adminServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config, kratos.Registrar(d.rec))
	if err != nil {
		return nil, err
	}
	s.GRPC.Use("/*", stamp("admin"))
	s.GRPC.RegisterService(&tagServiceDesc, tagImpl{tag: "admin"})
	return s, nil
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

// recorder is an in-memory registry.Registrar that records registrations so the
// self-test can observe that the registrar option was wired into both apps.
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
	smoke.Run(runTest, "grpcurl -plaintext -d '{}' 127.0.0.1:18111 middleware.Tag/Get ; grpcurl -plaintext -d '{}' 127.0.0.1:18112 middleware.Tag/Get")
}

// The parameter is what the self-test is given: the addresses of the
// spring.kratos-grpc.api and spring.kratos-grpc.admin entries, and the
// recorder both kratos.Apps register into.
func runTest(ctx context.Context, ts *struct {
	APIAddr   string    `value:"${spring.kratos-grpc.api.addr}"`
	AdminAddr string    `value:"${spring.kratos-grpc.admin.addr}"`
	Recorder  *recorder `autowire:""`
}) {
	assertTag(ctx, ts.APIAddr, "api")
	assertTag(ctx, ts.AdminAddr, "admin")

	// The registrar option was applied by both kratos.Apps: the recorder saw both
	// configured names. Registration happens after each server starts, so give
	// it a bounded wait.
	var names []string
	smoke.Until(func() bool {
		var eps map[string][]string
		names, eps = ts.Recorder.snapshot()
		return len(names) >= 2 && len(eps["kratos-grpc-middleware-api"]) > 0 && len(eps["kratos-grpc-middleware-admin"]) > 0
	}, 8*time.Second, "registrar to see both configured names and their endpoints")
	fmt.Println("registrar recorded:", names)

}

func assertTag(ctx context.Context, addr, want string) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", addr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	var md metadata.MD
	smoke.Retry(func() error {
		callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		md = nil
		return conn.Invoke(callCtx, "/middleware.Tag/Get", &wrapperspb.StringValue{}, resp, grpc.Header(&md))
	}, 8*time.Second, "call "+addr)
	if got := resp.GetValue(); got != want {
		smoke.Fail("%s answered %q, want %q (wrong Server bean selected)", addr, got, want)
	}
	if got := md.Get("x-instance"); len(got) != 1 || got[0] != want {
		smoke.Fail("%s x-instance = %v, want %s (native middleware did not run)", addr, got, want)
	}
	fmt.Printf("%s -> %s (x-instance=%s)\n", addr, want, want)
}
