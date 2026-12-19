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

package starters

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/genericclient"
	"github.com/cloudwego/kitex/pkg/generic"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
)

// kitexServer is an application Server bean for the Kitex side: it builds the
// server through StarterKitex.NewInstance and registers the generic echo
// service on it, recording what the starter handed it.
type kitexServer struct {
	g       generic.Generic
	reply   string
	ran     atomic.Bool
	gotName atomic.Value
	gotCfg  atomic.Value
}

func (d *kitexServer) Build(_ context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	d.ran.Store(true)
	d.gotName.Store(name)
	d.gotCfg.Store(config.Name)
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	if err := instance.Server.RegisterService(generic.ServiceInfoWithGeneric(d.g), &echoHandler{reply: d.reply}); err != nil {
		return nil, err
	}
	return instance, nil
}

// TestKitexServerOwnsTheAssembly pins the Kitex side: the server serves on the
// configured addr through the application's Server bean; the configured service
// name reaches the bean through Config, while the name argument is the
// family name the starter passes for labels only.
func TestKitexServerOwnsTheAssembly(t *testing.T) {
	addr := freeAddr(t)
	d := &kitexServer{g: kitexGeneric(t), reply: "served"}

	gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", addr)
		app.Property("spring.kitex.name", "conformance")
		app.Provide(func() StarterKitex.Server { return d }).Name("kitex")
	}).RunTest(t, func(*serverSet) {
		if got := callEcho(t, d.g, "conformance", addr); !strings.Contains(got, "served") {
			t.Fatalf("Echo = %q, want a reply containing served", got)
		}
		if !d.ran.Load() {
			t.Fatal("the Server bean's Build did not run")
		}
		if got := d.gotCfg.Load(); got != "conformance" {
			t.Fatalf("Config.Name = %v, want conformance: configuration reaches the Server bean through Config", got)
		}
		if got := d.gotName.Load(); got != "kitex" {
			t.Fatalf("Build name = %v, want the family name kitex (opaque to the bean)", got)
		}
	})
}

// TestKitexServerBeanMustCarryTheFamilyName pins the single-instance naming
// rule: a Server bean under any other name serves nothing, and the configured
// family fails validation naming the bean it looked for.
func TestKitexServerBeanMustCarryTheFamilyName(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Provide(func() StarterKitex.Server { return &kitexServer{g: kitexGeneric(t)} }).Name("api")
	}).Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want an error for the missing Server bean named kitex")
	}
	if !strings.Contains(err.Error(), "kitex") {
		t.Fatalf("Validate() = %v, want it to name the missing Server bean", err)
	}
}

// TestKitexNoServiceRefusesToRun pins what a Server bean that registers no
// service means at runtime: the standard assembly builds, but Kitex itself
// refuses to run a server with no service registered ("run: no service"). The
// starter neither hides nor softens that check — the server fails at Run with
// the framework's own message.
func TestKitexNoServiceRefusesToRun(t *testing.T) {
	instance, err := StarterKitex.NewInstance(StarterKitex.Config{Addr: freeAddr(t)})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	err = StarterKitex.NewServerStarter("kitex", instance).Run(context.Background(), firedSignal{})
	if err == nil || !strings.Contains(err.Error(), "no service") {
		t.Fatalf("Run() = %v, want Kitex's own \"no service\" error", err)
	}
}

// firedSignal is a ReadySignal whose readiness has already fired.
type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// kitexGeneric builds the JSON-generic thrift provider the testdata file
// describes, so the suite needs no generated stubs.
func kitexGeneric(t *testing.T) generic.Generic {
	t.Helper()
	p, err := generic.NewThriftFileProvider("echo.thrift", "testdata")
	if err != nil {
		t.Fatalf("thrift file provider: %v", err)
	}
	g, err := generic.JSONThriftGeneric(p)
	if err != nil {
		t.Fatalf("json thrift generic: %v", err)
	}
	return g
}

// echoHandler answers every generic call with a JSON EchoResponse-shaped body,
// which is what the generic client decodes.
type echoHandler struct{ reply string }

func (h echoHandler) GenericCall(context.Context, string, any) (any, error) {
	return fmt.Sprintf(`{"message":%q}`, h.reply), nil
}

// echoOnce performs a single generic Echo call.
func echoOnce(g generic.Generic, serviceName, addr string) (string, error) {
	cli, err := genericclient.NewClient(serviceName, g, client.WithHostPorts(addr))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	resp, err := cli.GenericCall(ctx, "Echo", `{"message":"ping"}`)
	if err != nil {
		return "", err
	}
	s, ok := resp.(string)
	if !ok {
		return "", fmt.Errorf("generic response type = %T, want string", resp)
	}
	return s, nil
}

// callEcho retries until the Kitex server has bound its listener and the
// Driver-registered service answers; Kitex binds inside Run.
func callEcho(t *testing.T, g generic.Generic, serviceName, addr string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for {
		reply, err := echoOnce(g, serviceName, addr)
		if err == nil {
			return reply
		}
		lastErr = err
		if time.Now().After(deadline) {
			t.Fatalf("Echo never succeeded: %v", lastErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
