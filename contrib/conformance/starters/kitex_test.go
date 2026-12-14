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
	"github.com/cloudwego/kitex/server"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
)

// TestKitexConfiguredAddrAndRegisterFunc pins the Kitex side: the server serves
// on the configured addr, the RegisterFunc is handed the configured service
// name, and a generic thrift service round-trips.
func TestKitexConfiguredAddrAndRegisterFunc(t *testing.T) {
	addr := freeAddr(t)
	g := kitexGeneric(t)
	var gotName atomic.Value

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", addr)
		app.Property("spring.kitex.name", "conformance")
		app.Provide(func() StarterKitex.RegisterFunc {
			return func(name string, s server.Server) error {
				gotName.Store(name)
				return s.RegisterService(generic.ServiceInfoWithGeneric(g), &echoHandler{reply: "served"})
			}
		})
	}).RunTest(t, func(*serverSet) {
		if got := callEcho(t, g, "conformance", addr); !strings.Contains(got, "served") {
			t.Fatalf("Echo = %q, want a reply containing served", got)
		}
		if got := gotName.Load(); got != "conformance" {
			t.Fatalf("RegisterFunc name = %v, want conformance", got)
		}
	})
}

// TestKitexRegisterFuncSelection pins the explicit register-func key: with two
// RegisterFunc beans, only the named one runs.
func TestKitexRegisterFuncSelection(t *testing.T) {
	addr := freeAddr(t)
	g := kitexGeneric(t)
	var one, two atomic.Bool

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", addr)
		app.Property("spring.kitex.name", "conformance")
		app.Property("spring.kitex.register-func", "one")
		app.Provide(func() StarterKitex.RegisterFunc {
			return func(_ string, s server.Server) error {
				one.Store(true)
				return s.RegisterService(generic.ServiceInfoWithGeneric(g), &echoHandler{reply: "one"})
			}
		}).Name("one")
		app.Provide(func() StarterKitex.RegisterFunc {
			return func(_ string, _ server.Server) error {
				two.Store(true)
				return nil
			}
		}).Name("two")
	}).RunTest(t, func(*serverSet) {
		if got := callEcho(t, g, "conformance", addr); !strings.Contains(got, "one") {
			t.Fatalf("Echo = %q, want a reply containing one", got)
		}
		if !one.Load() {
			t.Fatal("the selected RegisterFunc (one) did not run")
		}
		if two.Load() {
			t.Fatal("the unselected RegisterFunc (two) ran")
		}
	})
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

// callEcho retries until the Kitex server has bound its listener; Kitex binds
// inside Run.
func callEcho(t *testing.T, g generic.Generic, serviceName, addr string) string {
	t.Helper()
	cli, err := genericclient.NewClient(serviceName, g, client.WithHostPorts(addr))
	if err != nil {
		t.Fatalf("generic client: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		resp, err := cli.GenericCall(ctx, "Echo", `{"message":"ping"}`)
		cancel()
		if err == nil {
			s, ok := resp.(string)
			if !ok {
				t.Fatalf("generic response type = %T, want string", resp)
			}
			return s
		}
		lastErr = err
		if time.Now().After(deadline) {
			t.Fatalf("Echo never succeeded: %v", lastErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
