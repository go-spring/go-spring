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

// Command example-naming-etcd is the go-zero/zrpc service-discovery example.
// One zrpc server publishes itself under an etcd key while it serves; a zrpc
// client configured with only that key resolves the address and reaches the
// server. The app self-asserts the resolved call and exits non-zero on
// failure; check.sh additionally asserts the key is gone after shutdown.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	// The etcd endpoint the example's docker-compose.yml publishes.
	etcdHosts = "127.0.0.1:2379"
	// The key the server publishes under; the client names only the key.
	etcdKey = "greet-rpc"
)

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} }).Caller(1)

	// The OptionsFunc fills RpcServerConf.Etcd, a native field the starter
	// does not bind. zrpc then publishes this server under <key>/<lease> while
	// it serves and revokes it on shutdown.
	gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
		return func(_ StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
			conf.Etcd = discov.EtcdConf{
				Hosts: []string{etcdHosts},
				Key:   etcdKey,
			}
			return nil, nil
		}
	}).Caller(1)

	// The RegisterFunc registers the service; its constructor injects the
	// handler bean.
	gs.Provide(func(g *Greeter) StarterGoZeroZRPC.RegisterFunc {
		return func(s *grpc.Server) error {
			s.RegisterService(&greeterServiceDesc, &greetingService{greeter: g})
			return nil
		}
	}).Caller(1)
}

// Greeter is the bean the RegisterFunc injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

// The example declares its service by hand instead of generating it with
// goctl, so the example needs no protoc step. The shape is the one generated
// code uses: a grpc.ServiceDesc plus a method handler that decodes the request,
// calls the interceptor and then the service.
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
	return wrapperspb.String(s.greeter.greet(req.GetValue())), nil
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
	}, "docker compose up -d etcd && go run .")
}

// runTest builds a client that knows only the etcd key, then calls until the
// registered server answers. Resolution by key proves both the registry entry
// and the client-side lookup.
func runTest() {
	cli, err := zrpc.NewClient(zrpc.RpcClientConf{
		Etcd:         discov.EtcdConf{Hosts: []string{etcdHosts}, Key: etcdKey},
		Timeout:      3000,
		NonBlock:     true,
		BalancerName: "round_robin",
	})
	if err != nil {
		fail("create etcd client: %v", err)
	}
	conn := cli.Conn()
	defer func() { _ = conn.Close() }()

	deadline := time.Now().Add(20 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		got, err := callGreet(conn, "world")
		if err != nil {
			lastErr = err
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if got.GetValue() != "Hi, world" {
			fail("unexpected greeting: got %q", got.GetValue())
		}
		fmt.Println("Response:", got.GetValue())
		fmt.Println("PASS: server reached via etcd key", etcdKey)
		return
	}
	fail("server not reached via etcd key %q (last error %v)", etcdKey, lastErr)
}

func callGreet(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	resp := new(wrapperspb.StringValue)
	err := conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp)
	return resp, err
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
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
