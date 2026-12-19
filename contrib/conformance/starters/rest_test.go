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
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

// restRoute is what the test Server beans mount: a method, a path and a handler.
type restRoute struct {
	method  string
	path    string
	handler http.HandlerFunc
}

// restServer is an application Server bean for the go-zero/rest side: it
// builds the server through StarterGoZeroREST.NewInstance and mounts one route
// on the native rest.Server, recording that it ran.
type restServer struct {
	route restRoute
	ran   atomic.Bool
}

func (d *restServer) Build(_ context.Context, name string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	d.ran.Store(true)
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	instance.REST.AddRoute(rest.Route{Method: d.route.method, Path: d.route.path, Handler: d.route.handler})
	return instance, nil
}

// TestGoZeroRestNativeConfigOwnsEndpoint pins the rest starter's two contract
// points in one run: the native config file is loaded by go-zero's own loader
// (MaxBytes takes effect), and the entry's addr — not the file's Host/Port —
// owns the listener.
func TestGoZeroRestNativeConfigOwnsEndpoint(t *testing.T) {
	fileAddr := freeAddr(t)
	entryAddr := freeAddr(t)
	host, port, err := net.SplitHostPort(fileAddr)
	if err != nil {
		t.Fatalf("split %s: %v", fileAddr, err)
	}

	cfg := filepath.Join(t.TempDir(), "api.yaml")
	body := fmt.Sprintf("Name: conformance\nMode: dev\nHost: %s\nPort: %s\nTimeout: 2000\nMaxBytes: 64\n", host, port)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	d := &restServer{route: restRoute{method: http.MethodPost, path: "/echo", handler: func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprintf(w, "%d", n)
	}}}

	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", entryAddr)
		app.Property("spring.go-zero-rest.config-file", cfg)
		app.Provide(func() StarterGoZeroREST.Server { return d }).Name("go-zero-rest")
	}).RunTest(t, func(*serverSet) {
		waitHTTP(t, http.MethodPost, "http://"+entryAddr+"/echo")

		// MaxBytes: 64 is a native RestConf field from the file. A 100-byte
		// body must be rejected by go-zero's own middleware.
		if code, err := httpStatus(http.MethodPost, "http://"+entryAddr+"/echo", strings.Repeat("x", 100)); err != nil {
			t.Fatalf("oversized request: %v", err)
		} else if code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversized request: got status %d, want 413", code)
		}
		if code, err := httpStatus(http.MethodPost, "http://"+entryAddr+"/echo", "hello"); err != nil {
			t.Fatalf("small request: %v", err)
		} else if code != http.StatusOK {
			t.Fatalf("small request: got status %d, want 200", code)
		}

		// The file's endpoint is replaced by addr, never served.
		assertNotListening(t, fileAddr)
		if !d.ran.Load() {
			t.Fatal("the Server bean's Build did not run")
		}
	})
}

// TestGoZeroRestServerBeanMustCarryTheFamilyName pins the single-instance
// naming rule: a Server bean under any other name serves nothing, and the
// configured family fails validation naming the bean it looked for.
func TestGoZeroRestServerBeanMustCarryTheFamilyName(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", "127.0.0.1:0")
		app.Provide(func() StarterGoZeroREST.Server { return &restServer{} }).Name("api")
	}).Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want an error for the missing Server bean named go-zero-rest")
	}
	if !strings.Contains(err.Error(), "go-zero-rest") {
		t.Fatalf("Validate() = %v, want it to name the missing Server bean", err)
	}
}
