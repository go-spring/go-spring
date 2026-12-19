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

// Command examples/discovery-zookeeper serves one Triple server registered in
// ZooKeeper, then discovers it by interface and group instead of dialing an
// address. The registry is not a starter key: conf/dubbogo.yaml carries
// dubbo-go's native registries block, which spring.dubbo.global.config-file
// hands to the process-level instance. The consumer is built on that same
// injected instance, so the native consumer: block also applies — one instance
// is both the provider and the client.
//
// dubbo-go serves at most one server per protocol kind per process, so the
// provider and the consumer share this process: the point is the lookup path,
// not load balancing across servers. See the README for that boundary.
//
// check.sh starts ZooKeeper, runs this example, and the example exits non-zero
// when the discovered call fails.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/discovery-zookeeper/idl/proto"
)

const (
	// group separates this service from other greet.GreetService providers in
	// the same registry; both sides must name it. The registry address and the
	// application name live in conf/dubbogo.yaml.
	group = "naming"
)

// smokeClient is the starter's *client.Client, captured when the container
// wires the bean below. smoke.Main starts the check before wiring completes, so
// dialClient waits for it. Exporting the bean as a Rooter is what makes an
// otherwise uninjected bean get built at all.
var smokeClient *client.Client

type clientRef struct{}

func dialClient() *client.Client {
	start := time.Now()
	for smokeClient == nil {
		if time.Since(start) > 30*time.Second {
			smoke.Fail("starter client bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return smokeClient
}

func init() {
	// The starter registers no service: the Server bean named after the entry
	// registers the example's.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("naming")

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]()
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	// The instance name is opaque to a Server bean — it may label with it, never
	// branch on it — and here it goes into every reply, so the caller can
	// tell which registered server answered.
	if err := greet.RegisterGreetServiceHandler(n,
		&GreetProvider{instance: name}, server.WithGroup(group)); err != nil {
		return nil, err
	}
	return instance, nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// instance is the spring.dubbo.server entry name, so a reply names its server.
	instance string
}

func (p *GreetProvider) Greet(_ context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{
		Greeting: "Hello from " + p.instance + " over ZooKeeper, " + req.Name + "!",
	}, nil
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest discovers the service through ZooKeeper and asserts a real call. The
// consumer never names the server's address: client.WithClientRegistry gives it
// the registry, and NewGreetService resolves greet.GreetService in the group
// the provider registered under.
func runTest() {
	ctx := context.Background()
	// Wiring constructs the client bean; smoke.Main starts this check just before
	// that, so wait for it to appear. The client is built on the instance, so
	// the file's registry and consumer defaults apply.
	svc, err := greet.NewGreetService(dialClient(), client.WithGroup(group))
	if err != nil {
		smoke.Fail("resolve greet.GreetService from ZooKeeper: %v", err)
	}

	// The provider registers once the container is ready; retry until it
	// appears in the registry, bounded to 30s.
	var rsp *greet.GreetResponse
	start := time.Now()
	for {
		rsp, err = svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
		if err == nil {
			break
		}
		if time.Since(start) > 30*time.Second {
			smoke.Fail("call through ZooKeeper discovery: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if want := "Hello from naming over ZooKeeper, Go-Spring!"; rsp.Greeting != want {
		smoke.Fail("discovered greeting: got %q want %q", rsp.Greeting, want)
	}
	fmt.Println("discovered call:", rsp.Greeting)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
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
