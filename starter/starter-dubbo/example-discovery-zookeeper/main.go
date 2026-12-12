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

// Command example-discovery-zookeeper serves one Triple server registered in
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

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/example-discovery-zookeeper/idl/proto"
)

const (
	// group separates this service from other greet.GreetService providers in
	// the same registry; both sides must name it. The registry address and the
	// application name live in conf/dubbogo.yaml.
	group = "naming"
)

func init() {
	// The starter registers no service: this RegisterFunc registers the
	// example's, dispatching on the server entry's name. Because the bean is
	// injected into the server, its constructor runs at wiring time — that is
	// where the process-level instance is captured for the consumer below
	// (the starter exposes it by type; unreferenced beans are never built).
	gs.Provide(func(ins *dubbo.Instance) StarterDubbo.RegisterFunc {
		appInstance = ins
		return func(name string, s *server.Server) error {
			return greet.RegisterGreetServiceHandler(s,
				&GreetProvider{instance: name}, server.WithGroup(group))
		}
	}).Caller(1)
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
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest discovers the service through ZooKeeper and asserts a real call. The
// consumer never names the server's address: client.WithClientRegistry gives it
// the registry, and NewGreetService resolves greet.GreetService in the group
// the provider registered under.
func runTest() {
	ctx := context.Background()
	// Wiring constructs the RegisterFunc bean (and captures the instance);
	// RunSmoke starts this check just before that, so wait for it to appear.
	var ins *dubbo.Instance
	for start := time.Now(); ; {
		if appInstance != nil {
			ins = appInstance
			break
		}
		if time.Since(start) > 30*time.Second {
			fail("starter instance bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cli, err := ins.NewClient(client.WithClientNoCheck())
	if err != nil {
		fail("create client on the starter instance: %v", err)
	}
	svc, err := greet.NewGreetService(cli, client.WithGroup(group))
	if err != nil {
		fail("resolve greet.GreetService from ZooKeeper: %v", err)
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
			fail("call through ZooKeeper discovery: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if want := "Hello from naming over ZooKeeper, Go-Spring!"; rsp.Greeting != want {
		fail("discovered greeting: got %q want %q", rsp.Greeting, want)
	}
	fmt.Println("discovered call:", rsp.Greeting)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// appInstance is the starter's process-level instance, captured when the
// RegisterFunc bean is wired. The consumer dials through it, so its registries
// and native consumer: config apply.
var appInstance *dubbo.Instance

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
