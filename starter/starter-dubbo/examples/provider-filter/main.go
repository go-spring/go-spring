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

// Command examples/provider-filter answers one question: does dubbo-go's extension
// mechanism need a Go-Spring-specific seam? It does not. The application
// registers a custom provider filter through dubbo-go's own
// extension.SetFilter, selects it by name in the native dubbogo.yaml, and the
// filter is built from a bean the container injected — no starter API involved.
//
// The registration happens inside the Server bean, after the container has
// built its beans and before the server exports its services. dubbo-go builds
// the provider filter chain at Export time (Serve), so the name is resolvable
// when it is needed. A plugin that is resolved while dubbo.NewInstance builds
// the instance (registry, config center, metadata report, otel exporter,
// logger) cannot use this timing and must be registered from package init
// instead; such a plugin cannot take injected dependencies.
//
// No registry is involved: the smoke client dials the address directly. The app
// self-asserts the call and the filter's record, and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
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
	addr = "127.0.0.1:20002"
	// echoInterface is the classic-Dubbo interface name. In non-IDL mode the
	// provider publishes under this name and the consumer dials it by the same
	// string, which is what a Java consumer would use.
	echoInterface = "com.example.EchoService"
	// filterName is registered by the code and selected by
	// provider.filter in conf/dubbogo.yaml. That name is the whole contract.
	filterName = "gate"
)

// gate is the bean the filter is built from. Keeping the counter here, rather
// than in the filter, proves the filter instance received the container's bean:
// the smoke assertion reads the same object the filter mutated.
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

// gateFilter is an ordinary dubbo-go provider filter. It is not tied to
// Go-Spring at all; it only happens to be built with a container bean.
type gateFilter struct {
	gate *gate
}

func (f *gateFilter) Invoke(ctx context.Context, invoker base.Invoker, inv base.Invocation) result.Result {
	// The filter records the method before delegating down the chain.
	f.gate.hit(inv.MethodName())
	return invoker.Invoke(ctx, inv)
}

func (f *gateFilter) OnResponse(ctx context.Context, res result.Result, invoker base.Invoker,
	inv base.Invocation) result.Result {
	return res
}

var gateBean = &gate{}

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
	// The bean exists before the Server bean is built; the filter factory
	// closes over the same instance, so the smoke test can observe it.
	gs.Provide(func() *gate { return gateBean }).Name("gate")

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]()

	gs.Provide(func(asm *StarterDubbo.Assembly, g *gate) StarterDubbo.Server { return &apiServer{asm: asm, g: g} }).Name("api")
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
	g   *gate
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	// dubbo-go'n own extension point: no starter wrapper. The closure
	// captures the injected bean, which is what a starter API would have
	// made awkward to express.
	extension.SetFilter(filterName, func() filter.Filter {
		return &gateFilter{gate: s.g}
	})
	// The filter is selected by provider.filter in the native file, not
	// by an option here.
	if err := n.Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return instance, nil
}

// EchoProvider implements the classic-Dubbo EchoService. There is no code
// generator for non-Triple protocols: dubbo-go reflects over the exported
// methods, and Reference pins the interface name the consumer dials.
type EchoProvider struct{}

func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	return "Hello, " + name + "!", nil
}

// Reference pins the exported interface name so the provider and consumer do
// not have to agree on the Go struct name.
func (p *EchoProvider) Reference() string { return echoInterface }

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest calls the served method and asserts both what the handler returned
// and what the filter recorded: the filter was built from the injected bean and
// was selected by the native config, with no code in between.
func runTest() {
	ctx := context.Background()
	conn, err := dialClient().Dial(echoInterface,
		client.WithURL("dubbo://"+addr),
		client.WithProtocolDubbo(),
	)
	if err != nil {
		smoke.Fail("dial %s: %v", echoInterface, err)
	}
	var reply string
	if err := conn.CallUnary(ctx, []any{"filter"}, &reply, "Echo"); err != nil {
		smoke.Fail("dubbo call: %v", err)
	}
	if want := "Hello, filter!"; reply != want {
		smoke.Fail("reply: got %q want %q", reply, want)
	}
	fmt.Println("reply:", reply)

	calls, methods := gateBean.snapshot()
	if calls != 1 {
		smoke.Fail("filter calls: got %d want 1 (provider.filter did not select %q)", calls, filterName)
	}
	if len(methods) != 1 || methods[0] != "Echo" {
		smoke.Fail("filter methods: got %v want [Echo]", methods)
	}
	fmt.Println("filter:", filterName, "calls:", calls, "methods:", methods)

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
