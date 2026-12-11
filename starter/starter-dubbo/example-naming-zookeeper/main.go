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

// Command example-naming-zookeeper serves one Triple instance registered in
// ZooKeeper, then discovers it by interface and group instead of dialing an
// address. The registry is not a starter key: the REPLACE driver appends
// dubbo.WithRegistry while it assembles the instance, and the client uses the
// matching client.WithClientRegistry.
//
// dubbo-go serves at most one server per process, so the provider and the
// consumer share this process: the point is the lookup path, not load
// balancing across instances. See the README for that boundary.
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
	"dubbo.apache.org/dubbo-go/v3/registry"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/example-naming-zookeeper/idl/proto"
)

const (
	// zkAddr is the registry both sides use. check.sh maps the container's
	// 2181 to this host address, so the provider's registered endpoint and the
	// consumer's lookup see the same server.
	zkAddr = "127.0.0.1:2181"
	// appName is the dubbo application name, shared by both sides: dubbo-go's
	// application-level discovery publishes instances under the application
	// name and looks them up through it. It matches spring.dubbo.naming.name.
	appName = "greeter-naming"
	// group separates this service from other greet.GreetService providers in
	// the same registry; both sides must name it.
	group = "naming"
)

func init() {
	// A custom Driver bean coexists with the bundled DefaultDriver, so the
	// configured instance names the one it uses in its ${driver} key.
	gs.Provide(func() StarterDubbo.Driver {
		return zkDriver{}
	}).Name("dubboZKDriver").Caller(1)
}

// zkDriver is the REPLACE shape: the standard assembly plus the native
// dubbo.WithRegistry option, which registers the exported service in ZooKeeper
// when the server starts serving.
type zkDriver struct{}

func (zkDriver) CreateServer(_ context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, dubbo.WithRegistry(
		registry.WithZookeeper(),
		registry.WithAddress(zkAddr),
	))
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(svr,
		&GreetProvider{instance: name}, server.WithGroup(group)); err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// instance is the spring.dubbo entry name, so a reply names its server.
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
	svc := discover()

	// The provider registers once the container is ready; retry until it
	// appears in the registry, bounded to 30s.
	var rsp *greet.GreetResponse
	var err error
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

// discover builds a dubbo-go instance that knows only the application name and
// the registry, then resolves the interface and group through it. Building the
// client from the instance carries the same application name as the provider,
// which is what dubbo-go's application-level discovery publishes instances
// under. WithClientNoCheck keeps construction from failing before the
// provider's registration has propagated; the call loop above waits instead.
func discover() greet.GreetService {
	ins, err := dubbo.NewInstance(
		dubbo.WithName(appName),
		dubbo.WithRegistry(
			registry.WithZookeeper(),
			registry.WithAddress(zkAddr),
		),
	)
	if err != nil {
		fail("create discovery instance: %v", err)
	}
	cli, err := ins.NewClient(client.WithClientNoCheck())
	if err != nil {
		fail("create registry client: %v", err)
	}
	svc, err := greet.NewGreetService(cli, client.WithGroup(group))
	if err != nil {
		fail("resolve greet.GreetService from ZooKeeper: %v", err)
	}
	return svc
}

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
