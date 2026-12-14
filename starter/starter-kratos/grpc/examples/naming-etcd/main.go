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

// Command example wires the native kratos etcd registry through OptionsFunc:
// kratos.Registrar(etcd.New(cli)) is a native kratos.Option, so the app
// publishes its own name and endpoints on start and revokes them on stop. The
// self-test resolves the name back through the same registry and calls the
// discovered endpoint. It needs a real etcd (docker-compose.yml).
package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	etcdreg "github.com/go-kratos/kratos/contrib/registry/etcd/v2"
	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/registry"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	name   = "kratos-naming"
	method = "/naming.Greet/Greet"
)

func init() {
	// The constructor is the bean seam: it builds the native registrar from the
	// configured etcd address and returns it as an OptionsFunc.
	gs.Provide(newOptions,
		gs.TagArg("${kratos.naming.etcd:=127.0.0.1:2379}"),
	).Caller(1)

	gs.Provide(func() StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().RegisterService(&greetDesc, greetImpl{})
			return nil
		}
	}).Name("apiRegister").Caller(1)
}

// newOptions builds the etcd registrar the app publishes into. It is invoked
// while the bean graph is constructed, so a connection failure surfaces then.
func newOptions(addr string) (StarterKratosGRPC.OptionsFunc, error) {
	cli, err := clientv3.New(clientv3.Config{Endpoints: []string{addr}})
	if err != nil {
		return nil, err
	}
	reg := etcdreg.New(cli)
	return func(StarterKratosGRPC.Config) ([]kratos.Option, error) {
		return []kratos.Option{kratos.Registrar(reg)}, nil
	}, nil
}

type greetImpl struct{}

func (greetImpl) Greet(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String("hello from etcd"), nil
}

type greetServer interface {
	Greet(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

var greetDesc = grpc.ServiceDesc{
	ServiceName: "naming.Greet",
	HandlerType: (*greetServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Greet",
		Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			in := new(wrapperspb.StringValue)
			if err := dec(in); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return srv.(greetServer).Greet(ctx, in)
			}
			info := &grpc.UnaryServerInfo{Server: srv, FullMethod: method}
			handler := func(ctx context.Context, req any) (any, error) {
				return srv.(greetServer).Greet(ctx, req.(*wrapperspb.StringValue))
			}
			return interceptor(ctx, in, info, handler)
		},
	}},
	Metadata: "naming.proto",
}

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "grpcurl -plaintext -d '{}' 127.0.0.1:18141 naming.Greet/Greet")
}

func runTest() {
	cli, err := clientv3.New(clientv3.Config{Endpoints: []string{"127.0.0.1:2379"}})
	if err != nil {
		fail("create etcd client: %v", err)
	}
	defer cli.Close()
	discovery := etcdreg.New(cli)

	// The app registers after its server starts; wait for the discovery entry.
	var inst *registry.ServiceInstance
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		insts, err := discovery.GetService(ctx, name)
		cancel()
		if err == nil && len(insts) > 0 {
			inst = insts[0]
			break
		}
		if time.Since(start) > 10*time.Second {
			fail("discover %q: %v (instances=%d)", name, err, len(insts))
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(inst.Endpoints) == 0 {
		fail("instance %q has no endpoints", name)
	}

	u, err := url.Parse(inst.Endpoints[0])
	if err != nil {
		fail("parse endpoint %q: %v", inst.Endpoints[0], err)
	}
	conn, err := grpc.NewClient(u.Host, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", u.Host, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, method, &wrapperspb.StringValue{}, resp)
		cancel()
		if err == nil || time.Since(start) > 5*time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		fail("call discovered endpoint %s: %v", u.Host, err)
	}
	if resp.GetValue() != "hello from etcd" {
		fail("reply: got %q", resp.GetValue())
	}
	fmt.Printf("PASS: server reached via etcd key %q at %s\n", name, u.Host)
	fmt.Println("SMOKE OK")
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
