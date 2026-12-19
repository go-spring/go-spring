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

// Command example shows the starter's core model: ONE process-level dubbo
// instance serving TWO servers on different protocols, each built by the
// Server bean named after its entry. The tri server
// exports the generated greet.GreetService; the classic dubbo server exports a
// non-IDL EchoService registered on the same struct-reflection path Java
// consumers use. Both servers are beans of the same instance, so they share the
// application identity and every native capability (registry, metrics, TLS...)
// the instance carries.
//
// Why different protocols: dubbo-go keys its internal health and reflection
// services by protocol kind in process-global maps, so two servers of the same
// kind collide with "service already defined". Different kinds (tri + dubbo)
// serve side by side.
//
// No registry is involved: each consumer dials its server directly. The app
// self-asserts both calls and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/multi-server-different-routes/idl/proto"
)

const (
	triAddr   = "127.0.0.1:20000"
	dubboAddr = "127.0.0.1:20001"
	// echoInterface is the classic-Dubbo interface name. In non-IDL mode the
	// provider publishes under this name and the consumer dials it by the same
	// string, which is what a Java consumer would use.
	echoInterface = "com.example.EchoService"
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
	// Two Server beans, each owning one server's services. A bean only serves
	// the entry it is named after, so neither server can pick up the other's
	// registration.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &triServer{asm: asm} }).Name("tri")
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &dubboServer{asm: asm} }).Name("dubbo")

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]()
}

// triServer registers the triple service on a server built by
// Assembly.NewServer.
type triServer struct {
	asm *StarterDubbo.Assembly
}

func (s *triServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(instance.Native, &GreetProvider{}); err != nil {
		return nil, err
	}
	return instance, nil
}

// dubboServer registers the echo service on a server built by
// Assembly.NewServer.
type dubboServer struct {
	asm *StarterDubbo.Assembly
}

func (s *dubboServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	if err := instance.Native.Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return instance, nil
}

// GreetProvider implements the Triple GreetServiceHandler generated from
// greet.proto.
type GreetProvider struct{}

func (p *GreetProvider) Greet(_ context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{Greeting: "tri: Hello, " + req.Name + "!"}, nil
}

// EchoProvider implements the classic-Dubbo EchoService. There is no code
// generator for non-Triple protocols: dubbo-go reflects over the exported
// methods, and Reference pins the interface name the consumer dials.
type EchoProvider struct{}

func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	return "dubbo: Hello, " + name + "!", nil
}

// Reference pins the exported interface name so the provider and consumer do
// not have to agree on the Go struct name.
func (p *EchoProvider) Reference() string { return echoInterface }

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest calls both servers through their own protocol and asserts the
// replies, proving the two beans were built on one instance and both serve.
func runTest() {
	ctx := context.Background()

	// Triple server: the generated stub, dialing the address directly.
	triSvc, err := greet.NewGreetService(dialClient(), client.WithURL(triAddr))
	if err != nil {
		smoke.Fail("create greet service: %v", err)
	}
	for start := time.Now(); ; {
		rsp, err := triSvc.Greet(ctx, &greet.GreetRequest{Name: "multi"})
		if err == nil {
			if want := "tri: Hello, multi!"; rsp.Greeting != want {
				smoke.Fail("tri reply: got %q want %q", rsp.Greeting, want)
			}
			fmt.Println("tri:", rsp.Greeting)
			break
		}
		if time.Since(start) > 5*time.Second {
			smoke.Fail("tri call: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Per-server protocol config proof: conf/dubbogo.yaml caps the tri protocol at
	// 4KiB, so a larger request is rejected; the dubbo server below still answers.
	_, err = triSvc.Greet(ctx, &greet.GreetRequest{Name: strings.Repeat("x", 8<<10)})
	if err == nil {
		smoke.Fail("oversized request: got nil error, want a receive-size rejection")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeResourceExhausted {
		smoke.Fail("oversized request: got code %d, want %d (ResourceExhausted): %v",
			code, triple_protocol.CodeResourceExhausted, err)
	}
	fmt.Println("tri oversized request rejected:", err)

	// Classic dubbo server: the URL names the protocol, the consumer dials the
	// interface by its Java-style name and calls the reflected method.
	conn, err := dialClient().Dial(echoInterface,
		client.WithURL("dubbo://"+dubboAddr),
		client.WithProtocolDubbo(),
	)
	if err != nil {
		smoke.Fail("dial %s: %v", echoInterface, err)
	}
	var reply string
	if err := conn.CallUnary(ctx, []any{"multi"}, &reply, "Echo"); err != nil {
		smoke.Fail("dubbo call: %v", err)
	}
	if want := "dubbo: Hello, multi!"; reply != want {
		smoke.Fail("dubbo reply: got %q want %q", reply, want)
	}
	fmt.Println("dubbo:", reply)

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
