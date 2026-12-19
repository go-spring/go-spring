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

// Command examples/naming-consul serves one Kitex service and calls it by name
// through Consul: the Server bean registers the server with
// server.WithRegistry, and the client resolves the service name with
// client.WithResolver. No address is hard-coded on the caller side.
//
// One process holds one Kitex server, so this example proves registration,
// resolution by name and deregistration — not load balancing. Multi-instance
// load balancing needs several processes; see the README's Limits.
//
// The app self-asserts, in order: the service is registered and answers by
// name; stopping the native server deregisters it through Kitex's Stop, so the
// resolver lists no instance and calls stop succeeding. It exits non-zero on
// the first failed assertion.
//
// CONSUL_ADDR (default 127.0.0.1:8500) points at the Consul HTTP API. The
// smoke test starts Consul and sets it.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
	"github.com/cloudwego/kitex/server"
	consul "github.com/kitex-contrib/registry-consul"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/naming-consul/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/naming-consul/kitex_gen/echo/echoservice"
)

// serviceName is the name the server registers under and the client resolves.
const serviceName = "echo-service"

// native is the server the Server bean built. The self-test stops it
// directly to observe deregistration; the container still owns the starter's
// lifecycle and will call its one-shot Stop at shutdown.
var native server.Server

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

// Build passes the Consul registry as a native option, keeps the native server
// for the self-test, then registers the service.
func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	r, err := consul.NewConsulRegister(consulAddr())
	if err != nil {
		return nil, err
	}
	instance, err := StarterKitex.NewInstance(config, server.WithRegistry(r))
	if err != nil {
		return nil, err
	}
	native = instance.Server
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

// consulAddr returns the Consul HTTP API address. The default matches the
// docker-compose service published on the host.
func consulAddr() string {
	if addr := os.Getenv("CONSUL_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:8500"
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct{}

// Echo returns a greeting for the request message.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: "Hello, " + req.Message}, nil
}

func main() {
	smoke.Main(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "The server listens on :8891 and registers as "+serviceName+"; follow the README commands in another terminal.")
}

// runTest asserts registration, resolution by name and deregistration against
// the real Consul started by check.sh.
func runTest() {
	ctx := context.Background()
	resolver, err := consul.NewConsulResolver(consulAddr())
	if err != nil {
		smoke.Fail("create consul resolver: %v", err)
	}

	// Registration happens ~1s after the server starts serving; poll the
	// resolver directly (it queries Consul, unlike the client's cached view).
	waitInstances(ctx, resolver, 1)
	fmt.Println("registered service:", serviceName)

	cli, err := echoservice.NewClient(serviceName, client.WithResolver(resolver))
	if err != nil {
		smoke.Fail("create client: %v", err)
	}

	// ---- the service answers by name ----
	deadline := time.Now().Add(30 * time.Second)
	for {
		rsp, err := call(ctx, cli)
		if err == nil {
			if want := "Hello, Go-Spring"; rsp != want {
				smoke.Fail("call by name: got %q want %q", rsp, want)
			}
			fmt.Println("call by name succeeded:", rsp)
			break
		}
		if time.Now().After(deadline) {
			smoke.Fail("call by name: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// ---- stop the native server: Kitex's Stop deregisters it ----
	if err := native.Stop(); err != nil {
		smoke.Fail("stop server: %v", err)
	}

	// The resolver reads Consul directly, so it shows the deregistration as
	// soon as Stop returned (the client's own cache refreshes within ~5s).
	waitInstances(ctx, resolver, 0)
	fmt.Println("deregistered service:", serviceName)

	// ---- calls stop succeeding ----
	deadline = time.Now().Add(20 * time.Second)
	for {
		if _, err := call(ctx, cli); err != nil {
			fmt.Println("after deregistration: calls no longer succeed")
			return
		}
		if time.Now().After(deadline) {
			smoke.Fail("after deregistration, calls still succeed")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// waitInstances polls the resolver until it lists want instances. The resolver
// reads Consul on every call, so this observes registration and deregistration
// without the client's cache in the way.
func waitInstances(ctx context.Context, resolver discovery.Resolver, want int) {
	deadline := time.Now().Add(30 * time.Second)
	for {
		result, err := resolver.Resolve(ctx, serviceName)
		// An empty service is reported as an error ("no service found"), so
		// judge the instance count, not err, when want is zero.
		if len(result.Instances) == want {
			return
		}
		if time.Now().After(deadline) {
			smoke.Fail("resolver: want %d instance(s), got %d (last error: %v)", want, len(result.Instances), err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func call(ctx context.Context, cli echoservice.Client) (string, error) {
	resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"})
	if err != nil {
		return "", err
	}
	return resp.Message, nil
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative paths resolve the same however the
// binary is launched.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
