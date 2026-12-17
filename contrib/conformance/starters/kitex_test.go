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
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
)

// kitexDriver is an application Driver for the Kitex side: it builds the server
// through StarterKitex.NewServer and registers the generic echo service on
// it, recording what the starter handed it.
type kitexDriver struct {
	g       generic.Generic
	reply   string
	ran     atomic.Bool
	gotName atomic.Value
	gotCfg  atomic.Value
}

func (d *kitexDriver) CreateServer(_ context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	d.ran.Store(true)
	d.gotName.Store(name)
	d.gotCfg.Store(c.Name)
	srv, err := StarterKitex.NewServer(c)
	if err != nil {
		return nil, err
	}
	if err := srv.Server().RegisterService(generic.ServiceInfoWithGeneric(d.g), &echoHandler{reply: d.reply}); err != nil {
		return nil, err
	}
	return srv, nil
}

// TestKitexDriverOwnsTheAssembly pins the Kitex side: the server serves on the
// configured addr through the application's Driver; the configured service
// name reaches the Driver through Config, while the name argument is the
// opaque family name the starter passes for labels only.
func TestKitexDriverOwnsTheAssembly(t *testing.T) {
	addr := freeAddr(t)
	d := &kitexDriver{g: kitexGeneric(t), reply: "served"}

	gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", addr)
		app.Property("spring.kitex.name", "conformance")
		app.Property("spring.kitex.driver", "api")
		app.Provide(func() StarterKitex.Driver { return d }).Name("api")
	}).RunTest(t, func(*serverSet) {
		if got := callEcho(t, d.g, "conformance", addr); !strings.Contains(got, "served") {
			t.Fatalf("Echo = %q, want a reply containing served", got)
		}
		if !d.ran.Load() {
			t.Fatal("the Driver's CreateServer did not run")
		}
		if got := d.gotCfg.Load(); got != "conformance" {
			t.Fatalf("Config.Name = %v, want conformance: configuration reaches the Driver through Config", got)
		}
		if got := d.gotName.Load(); got != "kitex" {
			t.Fatalf("CreateServer name = %v, want the family name kitex (opaque to the driver)", got)
		}
	})
}

// TestKitexDriverSelection pins the explicit driver key: with two Driver
// beans, only the one named by spring.kitex.driver is built through; the other
// is never asked to create a server.
func TestKitexDriverSelection(t *testing.T) {
	addr := freeAddr(t)
	g := kitexGeneric(t)
	one := &kitexDriver{g: g, reply: "one"}
	two := &kitexDriver{g: g, reply: "two"}

	gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", addr)
		app.Property("spring.kitex.name", "conformance")
		app.Property("spring.kitex.driver", "one")
		app.Provide(func() StarterKitex.Driver { return one }).Name("one")
		app.Provide(func() StarterKitex.Driver { return two }).Name("two")
	}).RunTest(t, func(*serverSet) {
		if got := callEcho(t, g, "conformance", addr); !strings.Contains(got, "one") {
			t.Fatalf("Echo = %q, want a reply containing one", got)
		}
		if !one.ran.Load() {
			t.Fatal("the selected Driver (one) did not run")
		}
		if two.ran.Load() {
			t.Fatal("the unselected Driver (two) ran")
		}
	})
}

// TestKitexAppDriverNeedsTheKey pins the other half of selection: an
// application Driver beside the bundled DefaultDriver with no driver key is an
// ambiguity, reported at Validate before anything starts.
func TestKitexAppDriverNeedsTheKey(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Provide(func() StarterKitex.Driver { return &kitexDriver{g: kitexGeneric(t)} }).Name("api")
	}).Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want an ambiguity error naming the two Driver beans")
	}
	for _, want := range []string{"found 2 beans", "kitex.driver", "api"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Validate() = %v, want it to name %q", err, want)
		}
	}
}

// TestKitexUnknownDriverFailsFast pins that a driver key naming no bean is a
// configuration error at Validate, never a silent fallback.
func TestKitexUnknownDriverFailsFast(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Property("spring.kitex.driver", "nope")
	}).Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want an error for the unknown driver bean")
	}
	if !strings.Contains(err.Error(), `cannot find bean for tag "nope"`) {
		t.Fatalf("Validate() = %v, want it to name the missing driver bean", err)
	}
}

// TestKitexNoServiceRefusesToRun pins what "no application Driver" means at
// runtime: the bundled DefaultDriver still assembles the server, but Kitex
// itself refuses to run a server with no service registered ("run: no
// service"). The starter neither hides nor softens that check — a family
// configured without a Driver validates at wiring and fails at Run with the
// framework's own message.
func TestKitexNoServiceRefusesToRun(t *testing.T) {
	srv, err := StarterKitex.NewServer(StarterKitex.Config{Addr: freeAddr(t)})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	err = srv.Run(context.Background(), firedSignal{})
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
