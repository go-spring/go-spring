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
// Two zrpc instances, assembled by one REPLACE Driver, publish themselves under
// the same etcd key while they serve; a zrpc client configured with only that
// key resolves both and reaches both. The app self-asserts the two instances
// through the x-instance response header and exits non-zero on failure.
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
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	// The etcd endpoint the example's docker-compose.yml publishes.
	etcdHosts = "127.0.0.1:2379"
	// Both instances publish under this one key; the client names only the key.
	etcdKey = "greet-rpc"
)

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} }).Caller(1)
	// One Driver serves both configured instances: it reads the instance name
	// the starter passes in, so each server can stamp that name on its replies.
	gs.Provide(func(g *Greeter) StarterGoZeroZRPC.Driver {
		return namingDriver{greeter: g}
	}).Name("namingDriver").Caller(1)
}

// Greeter is the bean the Driver injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

// namingDriver is the REPLACE shape. Besides registering the service, it fills
// RpcServerConf.Etcd — a native field the starter's three keys do not bind.
// zrpc then publishes this instance under <key>/<lease> while it serves, before
// accepting calls (internal.NewRpcPubServer wraps the server's Start).
type namingDriver struct {
	greeter *Greeter
}

func (d namingDriver) CreateServer(_ context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	conf := c.RpcServerConf()
	conf.Etcd = discov.EtcdConf{
		Hosts: []string{etcdHosts},
		Key:   etcdKey,
	}

	svr, err := zrpc.NewServer(conf, func(s *grpc.Server) {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.greeter})
	})
	if err != nil {
		return nil, err
	}
	// The interceptor labels every reply with the instance the Driver was asked
	// to build; the client uses the header to prove both instances were hit.
	svr.AddUnaryInterceptors(instanceInterceptor(name))
	return StarterGoZeroZRPC.NewServer(c, svr), nil
}

// instanceInterceptor stamps the instance name on every reply.
func instanceInterceptor(instance string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if err := grpc.SetHeader(ctx, metadata.Pairs("x-instance", instance)); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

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

// runTest builds a client that knows only the etcd key, then calls until both
// registered instances have answered. The two servers sit behind the same key,
// so reaching both proves the registry and the client-side resolution.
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

	counts := map[string]int{}
	deadline := time.Now().Add(20 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		got, md, err := callGreet(conn, "world")
		if err != nil {
			lastErr = err
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if got.GetValue() != "Hi, world" {
			fail("unexpected greeting: got %q", got.GetValue())
		}
		instance := md.Get("x-instance")
		if len(instance) != 1 {
			fail("got x-instance %v, want exactly one", instance)
		}
		counts[instance[0]]++
		fmt.Printf("Response from %s: %s (x-instance=%s)\n", instance[0], got.GetValue(), instance[0])
		if counts["api"] > 0 && counts["admin"] > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if counts["api"] == 0 || counts["admin"] == 0 {
		fail("both instances not reached via etcd key %q (counts %v, last error %v)",
			etcdKey, counts, lastErr)
	}
	fmt.Printf("x-instance counts: api=%d admin=%d\n", counts["api"], counts["admin"])
	fmt.Println("PASS: both instances reached via etcd key", etcdKey)
}

func callGreet(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, metadata.MD, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var md metadata.MD
	resp := new(wrapperspb.StringValue)
	err := conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp, grpc.Header(&md))
	return resp, md, err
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
