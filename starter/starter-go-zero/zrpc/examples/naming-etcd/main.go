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

// Command examples/naming-etcd is the go-zero/zrpc service-discovery example.
// One zrpc server publishes itself under an etcd key while it serves; a zrpc
// client configured with only that key resolves the address and reaches the
// server. The app self-asserts the resolved call and exits non-zero on
// failure; check.sh additionally asserts the key is gone after shutdown.
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"go-spring.org/starter-go-zero/zrpc/helloworld"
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
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })

	gs.Provide(func(g *Greeter) StarterGoZeroZRPC.Server { return &apiServer{g: g} }).Name("go-zero-zrpc")
}

// apiServer registers this example's service on a server built by NewInstance.
// zrpc builds the *grpc.Server when the server starts, so the registration is
// a ServiceRegistrar handed to NewInstance, not code that runs here.
type apiServer struct {
	g *Greeter
}

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	register := func(_ string, s *grpc.Server) error {
		helloworld.Register(s, &greetingService{greeter: d.g})
		return nil
	}
	return StarterGoZeroZRPC.NewInstance(config, nil, register)
}

// Greeter is the bean the Server bean injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

type greetingService struct {
	greeter *Greeter
}

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String(s.greeter.greet(req.GetValue())), nil
}

func main() {
	smoke.Main(func() {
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
		smoke.Fail("create etcd client: %v", err)
	}
	conn := cli.Conn()
	defer func() { _ = conn.Close() }()

	smoke.Retry(func() error {
		got, err := callGreet(conn, "world")
		if err != nil {
			return err
		}
		if got.GetValue() != "Hi, world" {
			smoke.Fail("unexpected greeting: got %q", got.GetValue())
		}
		fmt.Println("Response:", got.GetValue())
		fmt.Println("PASS: server reached via etcd key", etcdKey)
		return nil
	}, 20*time.Second, "server to be reached via etcd key "+etcdKey)
}

func callGreet(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(log.RootFields(), 2*time.Second)
	defer cancel()
	return helloworld.Greet(ctx, conn, name, nil)
}
