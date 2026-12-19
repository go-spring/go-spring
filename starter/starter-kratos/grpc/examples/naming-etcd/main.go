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

// Command example wires the native kratos etcd registry through the Server
// bean: kratos.Registrar(etcd.New(cli)) is a native kratos.Option, so the app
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
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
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
	// The Server constructor is the bean seam: it builds the native registrar
	// from the configured etcd address, and the Server hands it to NewInstance
	// as a kratos.Option.
	gs.Provide(newServer,
		gs.TagArg("${kratos.naming.etcd:=127.0.0.1:2379}"),
	).Name("api")
}

// newServer builds the etcd registrar the app publishes into and returns the
// Server that hands it to the server. It is invoked while the bean graph is
// constructed, so a connection failure surfaces then.
func newServer(addr string) (StarterKratosGRPC.Server, error) {
	cli, err := clientv3.New(clientv3.Config{Endpoints: []string{addr}})
	if err != nil {
		return nil, err
	}
	return &apiServer{reg: etcdreg.New(cli)}, nil
}

// apiServer registers this example's service on a server built by NewInstance
// with the etcd registrar as a native kratos.Option.
type apiServer struct {
	reg registry.Registrar
}

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config, kratos.Registrar(d.reg))
	if err != nil {
		return nil, err
	}
	s.GRPC.RegisterService(&greetDesc, greetImpl{})
	return s, nil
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
	smoke.Main(func() {
		runTest()
	}, "grpcurl -plaintext -d '{}' 127.0.0.1:18141 naming.Greet/Greet")
}

func runTest() {
	cli, err := clientv3.New(clientv3.Config{Endpoints: []string{"127.0.0.1:2379"}})
	if err != nil {
		smoke.Fail("create etcd client: %v", err)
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
			smoke.Fail("discover %q: %v (instances=%d)", name, err, len(insts))
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(inst.Endpoints) == 0 {
		smoke.Fail("instance %q has no endpoints", name)
	}

	u, err := url.Parse(inst.Endpoints[0])
	if err != nil {
		smoke.Fail("parse endpoint %q: %v", inst.Endpoints[0], err)
	}
	conn, err := grpc.NewClient(u.Host, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", u.Host, err)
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
		smoke.Fail("call discovered endpoint %s: %v", u.Host, err)
	}
	if resp.GetValue() != "hello from etcd" {
		smoke.Fail("reply: got %q", resp.GetValue())
	}
	fmt.Printf("PASS: server reached via etcd key %q at %s\n", name, u.Host)
	fmt.Println("SMOKE OK")
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
