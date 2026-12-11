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

// Command example-naming-consul serves one Kitex service from two instances
// and calls it by name through Consul: the Driver registers each instance with
// server.WithRegistry, and the client resolves the service name with
// client.WithResolver. No address is hard-coded on the caller side; the
// resolver returns both instances and Kitex's load balancer spreads the calls
// between them.
//
// The app self-asserts, in order: both instances are registered and answer;
// stopping one deregisters it through Kitex's Stop; the resolver then returns
// one instance and only the surviving one answers. It exits non-zero on the
// first failed assertion.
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
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
	"github.com/cloudwego/kitex/server"
	consul "github.com/kitex-contrib/registry-consul"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/example-naming-consul/kitex_gen/echo"
	"go-spring.org/starter-kitex/example-naming-consul/kitex_gen/echo/echoservice"
)

// serviceName is the one name both instances register under and the client
// resolves. It is deliberately unrelated to the config entry names "a"/"b":
// those name the processes' instances, this names the service.
const serviceName = "echo-service"

func init() {
	gs.Provide(func() StarterKitex.Driver { return registryDriver{} }).Name("kitexRegistryDriver").Caller(1)
}

// consulAddr returns the Consul HTTP API address. The default matches the
// docker-compose service published on the host.
func consulAddr() string {
	if addr := os.Getenv("CONSUL_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:8500"
}

// EchoServiceImpl implements the thrift-generated EchoService. Every instance
// carries its config entry name, so the caller can tell which one answered.
type EchoServiceImpl struct {
	instance string
}

// Echo returns "Hello, <message> from <instance>".
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: fmt.Sprintf("Hello, %s from %s", req.Message, s.instance)}, nil
}

// registeredServer is one assembled instance: the config entry name the
// self-test uses to pick it, and the server it hands to the container.
type registeredServer struct {
	instance string
	srv      *StarterKitex.Server
}

// registeredServers records every server the Driver assembled, so the
// self-test can stop one instance to observe deregistration. The container
// still owns the lifecycle; this is read-only wiring metadata.
var (
	serversMu sync.Mutex
	servers   []registeredServer
)

func recordServer(instance string, s *StarterKitex.Server) {
	serversMu.Lock()
	servers = append(servers, registeredServer{instance: instance, srv: s})
	serversMu.Unlock()
}

func snapshotServers() []registeredServer {
	serversMu.Lock()
	defer serversMu.Unlock()
	return append([]registeredServer(nil), servers...)
}

// registryDriver is the REPLACE shape: it starts from Config.ServerOptions,
// adds a Consul registry and the service, and returns the assembled server.
// The registry registers when Kitex's Run starts serving and deregisters when
// Stop runs, both driven by the starter's lifecycle.
type registryDriver struct{}

// CreateServer builds one instance and registers it under serviceName. name is
// the config entry name ("a" or "b"), which travels in every response.
func (registryDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	r, err := consul.NewConsulRegister(consulAddr())
	if err != nil {
		return nil, err
	}
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, server.WithRegistry(r))
	svr := server.NewServer(opts...)
	if err := echoservice.RegisterService(svr, &EchoServiceImpl{instance: name}); err != nil {
		return nil, err
	}
	s := StarterKitex.NewServer(c, svr)
	recordServer(name, s)
	return s, nil
}

func main() {
	gs.RunSmoke(runTest, "Two instances listen on :8891 and :8892; follow the README commands in another terminal.")
}

// runTest asserts registration, load balancing and deregistration against the
// real Consul started by check.sh.
func runTest() {
	ctx := context.Background()
	resolver, err := consul.NewConsulResolver(consulAddr())
	if err != nil {
		fail("create consul resolver: %v", err)
	}

	// Both registrations happen ~1s after the servers start serving; poll the
	// resolver directly (it queries Consul, unlike the client's cached view).
	addrs := waitInstances(ctx, resolver, 2)
	fmt.Println("registered instances:", strings.Join(addrs, ", "))

	cli, err := echoservice.NewClient(serviceName, client.WithResolver(resolver))
	if err != nil {
		fail("create client: %v", err)
	}

	// ---- both instances answer: the resolver returns two, the balancer spreads ----
	seen := map[string]int{}
	deadline := time.Now().Add(30 * time.Second)
	for len(seen) < 2 {
		inst, err := call(ctx, cli)
		if err != nil {
			if time.Now().After(deadline) {
				fail("call by name: %v (answered: %v)", err, seen)
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		seen[inst]++
		// Give the balancer a few rounds to visit both instances even when it
		// happens to pick the same one first.
		if time.Now().After(deadline) {
			fail("load balancing: want both instances to answer, got %v", seen)
		}
	}
	fmt.Printf("both instances answered: a=%d b=%d\n", seen["a"], seen["b"])

	// ---- stop instance b: Kitex's Stop deregisters it ----
	stopInstance("b")

	// The resolver reads Consul directly, so it shows the deregistration as
	// soon as Stop returned (the client's own cache refreshes within ~5s).
	addrs = waitInstances(ctx, resolver, 1)
	fmt.Println("instances after stopping b:", strings.Join(addrs, ", "))

	// ---- only the surviving instance answers ----
	deadline = time.Now().Add(20 * time.Second)
	ok := 0
	for ok < 5 {
		inst, err := call(ctx, cli)
		if err == nil {
			if inst != "a" {
				fail("after stopping b, instance %q answered", inst)
			}
			ok++
			continue
		}
		if time.Now().After(deadline) {
			fail("after stopping b, no call succeeded: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	fmt.Println("after stopping b: only a answered, 5/5 calls")
}

// waitInstances polls the resolver until it lists want instances. The resolver
// reads Consul on every call, so this observes registration and deregistration
// without the client's cache in the way.
func waitInstances(ctx context.Context, resolver discovery.Resolver, want int) []string {
	deadline := time.Now().Add(30 * time.Second)
	for {
		result, err := resolver.Resolve(ctx, serviceName)
		if err == nil && len(result.Instances) == want {
			addrs := make([]string, 0, len(result.Instances))
			for _, inst := range result.Instances {
				addrs = append(addrs, inst.Address().String())
			}
			return addrs
		}
		if time.Now().After(deadline) {
			fail("resolver: want %d instance(s), got %d (last error: %v)", want, len(result.Instances), err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// stopInstance stops the named instance through Kitex's own Stop. It calls the
// native server, not StarterKitex.Server.Stop: the container owns that one and
// will call it on shutdown, and the starter's Stop is one-shot.
func stopInstance(name string) {
	for _, r := range snapshotServers() {
		if r.instance != name {
			continue
		}
		if err := r.srv.Kitex().Stop(); err != nil {
			fail("stop instance %s: %v", name, err)
		}
		return
	}
	fail("instance %s not found", name)
}

func call(ctx context.Context, cli echoservice.Client) (string, error) {
	resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"})
	if err != nil {
		return "", err
	}
	// "Hello, Go-Spring from a"
	_, inst, ok := strings.Cut(resp.Message, " from ")
	if !ok {
		return "", fmt.Errorf("unexpected response %q", resp.Message)
	}
	return inst, nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
