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

// Command examples/router exercises dubbo-go's condition router. One process
// serves one classic-Dubbo provider into ZooKeeper and consumes it back through
// the same registry, so the routing chain has a real invoker to filter.
//
// The route rule lives in dubbo-go's config center (ZooKeeper), not in this
// file and not in Go-Spring config. check.sh seeds it under the service's
// condition-router key:
//
//	(configVersion v3.1)  method=Blocked  =>  host!=127.0.0.1
//
// The only provider is on 127.0.0.1, so an Echo call is untouched (the rule's
// from-condition names Blocked only) while a Blocked call is routed to an empty
// set and fails. That pair is the assertion: the router is active, and it
// filters rather than being ignored.
//
// No starter API is involved: the router is dubbo-go's, configured by its file
// and its config center.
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
)

const (
	// interfaceName is the classic-Dubbo service key. The router's config-center
	// key is this string plus "::" and ".condition-router".
	interfaceName = "com.example.EchoService"
)

// smokeClient is the starter's *client.Client, captured when the container
// wires the bean below. The consumer and the provider share the instance, so
// the registry and config-center blocks apply to both sides. smoke.Main starts
// the check before wiring completes, so dialClient waits for the bean;
// exporting it as a Rooter is what makes an otherwise uninjected bean get
// built at all.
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
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("api")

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
	if err := n.Register(&EchoProvider{}, nil, server.WithInterface(interfaceName)); err != nil {
		return nil, err
	}
	return instance, nil
}

// EchoProvider implements the classic-Dubbo interface. There is no code
// generator for non-Triple protocols: dubbo-go reflects over the exported
// methods, and Reference pins the interface name the consumer dials.
type EchoProvider struct{}

// Echo is not mentioned by the route rule, so it is routed normally.
func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	return "Hello, " + name + "!", nil
}

// Blocked matches the rule's from-condition; its destination strips the only
// provider, so the call must fail.
func (p *EchoProvider) Blocked(_ context.Context, name string) (string, error) {
	return "this reply must never reach the caller: " + name, nil
}

// Reference pins the exported interface name.
func (p *EchoProvider) Reference() string { return interfaceName }

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest proves both halves of the rule: Echo keeps working, Blocked is
// filtered out by the condition router.
func runTest() {
	ctx := context.Background()

	// Wiring constructs the client bean; smoke.Main starts this check just before
	// that, so wait for it to appear. The provider serves the classic dubbo
	// protocol (app.properties), so the reference asks for the same protocol;
	// the client defaults to triple.
	conn, err := dialClient().Dial(interfaceName, client.WithProtocolDubbo())
	if err != nil {
		smoke.Fail("dial %s through ZooKeeper: %v", interfaceName, err)
	}

	// The provider registers once the container is ready; retry until it
	// appears in the registry, bounded to 30s.
	var reply string
	start := time.Now()
	for {
		err = conn.CallUnary(ctx, []any{"router"}, &reply, "Echo")
		if err == nil {
			break
		}
		if time.Since(start) > 30*time.Second {
			smoke.Fail("Echo through ZooKeeper discovery: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if want := "Hello, router!"; reply != want {
		smoke.Fail("Echo reply: got %q want %q", reply, want)
	}
	fmt.Println("Echo allowed:", reply)

	// Blocked matches the rule and is routed away from the only provider. The
	// rule may still be loading when the first call runs, so retry until it
	// takes effect; a success after the deadline means the router was ignored.
	deadline := time.Now().Add(10 * time.Second)
	var blockedErr error
	for {
		reply = ""
		blockedErr = conn.CallUnary(ctx, []any{"router"}, &reply, "Blocked")
		if blockedErr != nil {
			break
		}
		if time.Now().After(deadline) {
			smoke.Fail("Blocked still succeeded (%q): the condition router did not filter the provider", reply)
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Println("Blocked filtered:", blockedErr)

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
}
