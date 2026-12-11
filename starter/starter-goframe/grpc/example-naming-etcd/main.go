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

// Command example is the goframe/grpc naming example: two instances register
// the same service name into etcd, and a client resolves that name to both
// instances without knowing either address.
//
// Three things have to line up:
//
//  1. The registry is set before any server is constructed. grpcx snapshots
//     gsvc.GetRegistry() in Server.New, so a registry installed afterwards is
//     never seen.
//  2. Both instances configure the same spring.goframe-grpc.<name>.name; that
//     is the service name they register and the client asks for.
//  3. The client gets its resolver from grpcx.Client.NewGrpcClientConn, which
//     turns a service name into a gsvc target and resolves it through the same
//     registry.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	etcd "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/example-naming-etcd/idl/echo"
)

const (
	serviceName  = "goframe-grpc-naming"
	instanceA    = "instance-a"
	instanceB    = "instance-b"
	defaultEtcd  = "127.0.0.1:2379"
	callDeadline = 15 * time.Second
)

func init() {
	// This must run before Go-Spring constructs the two servers: grpcx.Server.New
	// captures gsvc.GetRegistry() at construction time.
	registry := etcd.New(etcdAddr())
	gsvc.SetRegistry(registry)
	// grpcx's resolver builder was registered at package init with whatever
	// registry existed then (none), so it would not resolve service names. Re-register
	// it with the etcd registry; this also calls gsvc.SetRegistry again.
	grpcx.Resolver.Register(registry)
}

func etcdAddr() string {
	if addr := os.Getenv("ETCD_ADDR"); addr != "" {
		return addr
	}
	return defaultEtcd
}

func init() {
	// namingDriver is the only application Driver. The bundled DefaultDriver is
	// always registered too, so each entry names this bean explicitly.
	gs.Provide(func() StarterGoFrameGRPC.Driver { return namingDriver{} }).Name("namingDriver").Caller(1)
}

// namingDriver adds service registration on top of the standard assembly. The
// instance name (the gs entry name) goes into every response, so the caller can
// tell which registered instance answered.
type namingDriver struct {
	StarterGoFrameGRPC.DefaultDriver
}

func (d namingDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(svr.GRPC(), &echoService{instance: name})
	return svr, nil
}

type echoService struct {
	echo.UnimplementedEchoServiceServer
	instance string
}

func (s *echoService) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: s.instance + ":" + req.Message}, nil
}

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "etcdctl --endpoints=127.0.0.1:2379 get /gsvc --prefix --keys-only")

	// RunSmoke has stopped both servers, which deregisters them.
	assertDeregistered()
	assertPortClosed("127.0.0.1:8101")
	assertPortClosed("127.0.0.1:8102")
	fmt.Println("both instances deregistered and both listeners are closed after shutdown")
}

// runTest waits until both instances are registered, then calls the service by
// name until both have answered.
func runTest() {
	waitRegistered(2)

	conn, err := grpcx.Client.NewGrpcClientConn(serviceName)
	if err != nil {
		fail("resolve %q: %v", serviceName, err)
	}
	defer conn.Close()

	client := echo.NewEchoServiceClient(conn)
	seen := map[string]bool{}
	for start := time.Now(); time.Since(start) < callDeadline && len(seen) < 2; {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		resp, err := client.Echo(ctx, &echo.EchoRequest{Message: "hello"})
		cancel()
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		for _, instance := range []string{instanceA, instanceB} {
			if resp.Message == instance+":hello" {
				seen[instance] = true
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, instance := range []string{instanceA, instanceB} {
		if !seen[instance] {
			fail("service %q never reached %s; got %v", serviceName, instance, seen)
		}
	}
	fmt.Println("both registered instances answered:", seen)
}

// waitRegistered blocks until the registry lists want endpoints for serviceName.
func waitRegistered(want int) {
	for start := time.Now(); time.Since(start) < callDeadline; time.Sleep(50 * time.Millisecond) {
		got := endpointCount()
		if got == want {
			fmt.Printf("registry lists %d endpoint(s) for %s\n", got, serviceName)
			return
		}
	}
	fail("registry listed %d endpoint(s) for %s, want %d", endpointCount(), serviceName, want)
}

// assertDeregistered blocks briefly and fails if the service is still listed.
func assertDeregistered() {
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(50 * time.Millisecond) {
		if endpointCount() == 0 {
			fmt.Println("registry no longer lists", serviceName)
			return
		}
	}
	fail("registry still lists %d endpoint(s) for %s after shutdown", endpointCount(), serviceName)
}

func endpointCount() int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	services, err := gsvc.GetRegistry().Search(ctx, gsvc.SearchInput{Name: serviceName})
	if err != nil {
		fail("search %q: %v", serviceName, err)
	}
	count := 0
	for _, service := range services {
		count += len(service.GetEndpoints())
	}
	return count
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", addr)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to this source file's directory so
// conf/app.properties is found when the binary is started elsewhere.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		return
	}
	if err := os.Chdir(filepath.Dir(filename)); err != nil {
		panic(err)
	}
}
