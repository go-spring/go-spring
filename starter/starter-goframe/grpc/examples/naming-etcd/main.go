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
	"os"
	"time"

	etcd "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/examples/naming-etcd/idl/echo"
)

const (
	serviceName  = "goframe-grpc-naming"
	instanceA    = "instance-a"
	instanceB    = "instance-b"
	defaultEtcd  = "127.0.0.1:2379"
	callDeadline = 15 * time.Second
)

// addrA and addrB are the two instances' addresses (spring.goframe-grpc.instance-a
// and instance-b). They stay constants because they are also used after
// smoke.Run returns, where the test parameter is no longer available.
const (
	addrA = "127.0.0.1:18101"
	addrB = "127.0.0.1:18102"
)

// init installs the etcd registry before anything constructs a server. It
// must run first: grpcx.Server.New captures gsvc.GetRegistry() at construction
// time.
func init() {
	registry := etcd.New(etcdAddr())
	gsvc.SetRegistry(registry)
	// grpcx's resolver builder was registered at package init with whatever
	// registry existed then (none), so it would not resolve service names. Re-register
	// it with the etcd registry; this also calls gsvc.SetRegistry again.
	grpcx.Resolver.Register(registry)
	// One server type for both instances, registered under both entry names:
	// a Server bean only ever serves the entry it is named after.
	gs.Provide(func() StarterGoFrameGRPC.Server { return appServer{} }).Name(instanceA)
	gs.Provide(func() StarterGoFrameGRPC.Server { return appServer{} }).Name(instanceB)
}

func etcdAddr() string {
	if addr := os.Getenv("ETCD_ADDR"); addr != "" {
		return addr
	}
	return defaultEtcd
}

// appServer registers this example's service on a server built by NewInstance.
// The instance name it is handed is opaque — used here only as a label in the
// response, so the caller can tell which registered instance answered.
type appServer struct{}

func (appServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config,
	runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	s, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(s.GRPC, &echoService{instance: name})
	return s, nil
}

type echoService struct {
	echo.UnimplementedEchoServiceServer
	instance string
}

func (s *echoService) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: s.instance + ":" + req.Message}, nil
}

func main() {
	smoke.Run(runTest)

	// smoke.Run has stopped both servers, which deregisters them.
	assertDeregistered(serviceName)
	smoke.AssertPortClosed(addrA)
	smoke.AssertPortClosed(addrB)
	fmt.Println("both instances deregistered and both listeners are closed after shutdown")
}

// runTest waits until both instances are registered, then calls the service by
// name until both have answered.
func runTest(ctx context.Context) {
	waitRegistered(serviceName, 2, callDeadline)

	conn, err := grpcx.Client.NewGrpcClientConn(serviceName)
	if err != nil {
		smoke.Fail("resolve %q: %v", serviceName, err)
	}
	defer conn.Close()

	client := echo.NewEchoServiceClient(conn)
	seen := map[string]bool{}
	smoke.Until(func() bool {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		resp, err := client.Echo(ctx, &echo.EchoRequest{Message: "hello"})
		cancel()
		if err == nil {
			for _, instance := range []string{instanceA, instanceB} {
				if resp.Message == instance+":hello" {
					seen[instance] = true
				}
			}
		}
		return len(seen) >= 2
	}, callDeadline, "both instances to answer")
	fmt.Println("both registered instances answered:", seen)
}
