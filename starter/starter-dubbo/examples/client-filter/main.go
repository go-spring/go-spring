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

// Command examples/client-filter is the consumer-side counterpart of
// examples/provider-filter. One process serves a classic-Dubbo provider and consumes it
// through the starter's process-level *client.Client, with a custom consumer
// filter in between.
//
// The filter is registered with dubbo-go's own extension.SetFilter, built from
// a bean the container injected, and selected by consumer.filter in the native
// file. The starter adds no wrapper. The filter-setup bean is wired before the
// reference is dialed, which is the timing a consumer filter needs: dubbo-go
// builds the reference filter chain during Dial.
//
// The runner asserts both the reply and the filter's record, then stops the
// process so check.sh can verify a graceful exit. No registry is involved: the
// reference dials 127.0.0.1:20007 directly.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/common/extension"
	"dubbo.apache.org/dubbo-go/v3/filter"
	"dubbo.apache.org/dubbo-go/v3/protocol/base"
	"dubbo.apache.org/dubbo-go/v3/protocol/result"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterDubbo "go-spring.org/starter-dubbo"
)

const (
	addr = "127.0.0.1:20007"
	// echoInterface is the classic-Dubbo interface name used by both sides.
	echoInterface = "com.example.EchoService"
	// filterName is registered by the code and selected by consumer.filter in
	// conf/dubbogo.yaml. That name is the whole contract.
	filterName = "gate"
)

// gate is the bean the filter is built from. The runner reads the same object
// the filter mutated, so a filter that never ran fails the assertion.
type gate struct {
	mu      sync.Mutex
	calls   int
	methods []string
}

func (g *gate) hit(method string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	g.methods = append(g.methods, method)
}

func (g *gate) snapshot() (int, []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls, append([]string(nil), g.methods...)
}

// gateFilter is an ordinary dubbo-go consumer filter.
type gateFilter struct {
	gate *gate
}

func (f *gateFilter) Invoke(ctx context.Context, invoker base.Invoker, inv base.Invocation) result.Result {
	f.gate.hit(inv.MethodName())
	return invoker.Invoke(ctx, inv)
}

func (f *gateFilter) OnResponse(ctx context.Context, res result.Result, invoker base.Invoker,
	inv base.Invocation) result.Result {
	return res
}

// filterSetup is a marker bean: building it registers the filter extension,
// and EchoService depends on it, so registration always happens before the
// reference is dialed.
type filterSetup struct{}

var gateBean = &gate{}

// EchoProvider is the served classic-Dubbo implementation.
type EchoProvider struct{}

func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	return "Hello, " + name + "!", nil
}

// Reference pins the exported interface name.
func (p *EchoProvider) Reference() string { return echoInterface }

// EchoService is the typed reference. It depends on *client.Client (the
// starter's bean) and on *filterSetup, so the consumer filter exists before the
// reference is dialed.
//
// Dial is deferred to Connect, which the runner calls once the application is
// serving: a direct-URL reference connects during Dial, and dialing before the
// in-process server listens makes dubbo-go build an invoker chain over a nil
// invoker. Registry-backed references do not have this constraint.
type EchoService struct {
	cli  *client.Client
	mu   sync.Mutex
	conn *client.Connection
}

func NewEchoService(cli *client.Client, _ *filterSetup) *EchoService {
	return &EchoService{cli: cli}
}

// Connect dials the reference once. Later calls reuse the connection.
func (s *EchoService) Connect() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		return nil
	}
	conn, err := s.cli.Dial(echoInterface,
		client.WithURL("dubbo://"+addr),
		client.WithProtocolDubbo(),
	)
	if err != nil {
		return err
	}
	s.conn = conn
	return nil
}

func (s *EchoService) Echo(ctx context.Context, name string) (string, error) {
	var reply string
	if err := s.conn.CallUnary(ctx, []any{name}, &reply, "Echo"); err != nil {
		return "", err
	}
	return reply, nil
}

// Consumer is the runner: it calls the reference once the application is
// serving, asserts the reply and the filter's record, and stops the process.
type Consumer struct {
	svc  *EchoService
	gate *gate
}

func NewConsumer(svc *EchoService, g *gate) *Consumer {
	return &Consumer{svc: svc, gate: g}
}

// Run runs once every bean is wired, but the check must run in the background:
// the server this process serves starts only after startup completes, and a
// runner that blocks here would fail startup. The goroutine waits for the
// listener, then sends SIGTERM on success — which is why it also needs the
// signal handler gs installs after startup.
func (c *Consumer) Run(ctx context.Context) error {
	go c.check(ctx)
	return nil
}

func (c *Consumer) check(ctx context.Context) {
	// The provider is served by this same process. A direct-URL Dial connects
	// immediately, and dubbo-go panics if it cannot build an invoker chain, so
	// wait for the listener before dialing — dial once, not in a retry loop.
	start := time.Now()
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Since(start) > 30*time.Second {
			smoke.Fail("wait for %s: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := c.svc.Connect(); err != nil {
		smoke.Fail("dial %s: %v", addr, err)
	}

	var reply string
	var err error
	start = time.Now()
	for {
		reply, err = c.svc.Echo(ctx, "client")
		if err == nil {
			break
		}
		if time.Since(start) > 30*time.Second {
			smoke.Fail("client call: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if want := "Hello, client!"; reply != want {
		smoke.Fail("reply: got %q want %q", reply, want)
	}
	fmt.Println("reply:", reply)

	calls, methods := c.gate.snapshot()
	if calls != 1 {
		smoke.Fail("filter calls: got %d want 1 (consumer.filter did not select %q)", calls, filterName)
	}
	if len(methods) != 1 || methods[0] != "Echo" {
		smoke.Fail("filter methods: got %v want [Echo]", methods)
	}
	fmt.Println("filter:", filterName, "calls:", calls, "methods:", methods)

	// The marker check.sh greps.
	fmt.Println("SMOKE OK")
	// Through gs's signal handler, so the shutdown is graceful and the exit
	// code is zero.
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func init() {
	gs.Provide(func() *gate { return gateBean }).Name("gate")

	// Registering the extension is the whole setup: it captures the injected
	// bean, and the consumer.filter key in the native file selects it.
	gs.Provide(func(g *gate) *filterSetup {
		extension.SetFilter(filterName, func() filter.Filter {
			return &gateFilter{gate: g}
		})
		return &filterSetup{}
	})

	gs.Provide(NewEchoService)
	gs.Provide(NewConsumer).As[gs.Runner]()

	// The served side. The starter's server module consumes this bean, so a
	// Server bean is what makes the process serve at all.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("api")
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
	if err := n.Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return instance, nil
}

func main() {
	gs.Run()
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
