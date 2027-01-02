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
// The test asserts both the reply and the filter's record, then returns, which
// stops the process so check.sh can verify a graceful exit. No registry is
// involved: the reference dials 127.0.0.1:20007 directly.
package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/common/extension"
	"dubbo.apache.org/dubbo-go/v3/filter"
	"dubbo.apache.org/dubbo-go/v3/protocol/base"
	"dubbo.apache.org/dubbo-go/v3/protocol/result"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

const (
	// echoInterface is the classic-Dubbo interface name used by both sides.
	echoInterface = "com.example.EchoService"
	// filterName is registered by the code and selected by consumer.filter in
	// conf/dubbogo.yaml. That name is the whole contract.
	filterName = "gate"
)

// gate is the bean the filter is built from. The test reads the same object the
// filter mutated, so a filter that never ran fails the assertion.
type gate struct {
	mu      sync.Mutex
	calls   int
	methods []string
}

func newGate() *gate { return &gate{} }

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
// and the smoke test depends on it, so registration always happens before the
// reference is dialed.
type filterSetup struct{}

// EchoProvider is the served classic-Dubbo implementation.
type EchoProvider struct{}

func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	return "Hello, " + name + "!", nil
}

// Reference pins the exported interface name.
func (p *EchoProvider) Reference() string { return echoInterface }

// runTest dials the reference once the application is serving, calls it once
// and asserts both the reply and the filter's record.
func runTest(ctx context.Context, ts *struct {
	Cli  *client.Client `autowire:""`
	Gate *gate          `autowire:""`
	// Depending on the setup bean is what orders the test after it: building
	// that bean is what registers the filter.
	Setup *filterSetup `autowire:""`
	Addr  string       `value:"${spring.dubbo.server.api.addr}"`
}) {

	// The provider is served by this same process. A direct-URL Dial connects
	// immediately, and dubbo-go cannot build an invoker chain before the
	// listener exists, so wait for the listener, then dial once.
	smoke.WaitPort(ts.Addr, 30*time.Second)
	conn, err := ts.Cli.Dial(echoInterface,
		client.WithURL("dubbo://"+ts.Addr),
		client.WithProtocolDubbo(),
	)
	if err != nil {
		smoke.Fail("dial %s: %v", ts.Addr, err)
	}

	var reply string
	smoke.Retry(func() error {
		return conn.CallUnary(ctx, []any{"client"}, &reply, "Echo")
	}, 30*time.Second, "Echo call")
	if want := "Hello, client!"; reply != want {
		smoke.Fail("reply: got %q want %q", reply, want)
	}
	fmt.Println("reply:", reply)

	calls, methods := ts.Gate.snapshot()
	if calls != 1 {
		smoke.Fail("filter calls: got %d want 1 (consumer.filter did not select %q)", calls, filterName)
	}
	if len(methods) != 1 || methods[0] != "Echo" {
		smoke.Fail("filter methods: got %v want [Echo]", methods)
	}
	fmt.Println("filter:", filterName, "calls:", calls, "methods:", methods)
}

func init() {
	gs.Provide(newGate)

	// Registering the extension is the whole setup: it captures the injected
	// bean, and the consumer.filter key in the native file selects it.
	gs.Provide(func(g *gate) *filterSetup {
		extension.SetFilter(filterName, func() filter.Filter {
			return &gateFilter{gate: g}
		})
		return &filterSetup{}
	})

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
	smoke.Run(runTest)
}
