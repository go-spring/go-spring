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
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

// restRoute is what the test Drivers mount: a method, a path and a handler.
type restRoute struct {
	method  string
	path    string
	handler http.HandlerFunc
}

// restDriver is an application Driver for the go-zero/rest side: it builds
// the server through StarterGoZeroREST.NewServer and mounts one route on the
// native rest.Server, recording that it ran.
type restDriver struct {
	route restRoute
	ran   atomic.Bool
}

func (d *restDriver) CreateServer(_ context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	d.ran.Store(true)
	srv, err := StarterGoZeroREST.NewServer(c, nil)
	if err != nil {
		return nil, err
	}
	srv.REST().AddRoute(rest.Route{Method: d.route.method, Path: d.route.path, Handler: d.route.handler})
	return srv, nil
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

	d := &restDriver{route: restRoute{method: http.MethodPost, path: "/echo", handler: func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprintf(w, "%d", n)
	}}}

	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", entryAddr)
		app.Property("spring.go-zero-rest.config-file", cfg)
		app.Property("spring.go-zero-rest.driver", "api")
		app.Provide(func() StarterGoZeroREST.Driver { return d }).Name("api")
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
	})
}

// TestGoZeroRestDriverSelection pins the explicit driver key: with two Driver
// beans, only the one named by spring.go-zero-rest.driver is built through.
func TestGoZeroRestDriverSelection(t *testing.T) {
	addr := freeAddr(t)
	one := &restDriver{route: restRoute{method: http.MethodGet, path: "/which", handler: func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "one")
	}}}
	two := &restDriver{}

	gs.Configure(func(app gs.App) {
		app.Property("spring.go-zero-rest.addr", addr)
		app.Property("spring.go-zero-rest.driver", "one")
		app.Provide(func() StarterGoZeroREST.Driver { return one }).Name("one")
		app.Provide(func() StarterGoZeroREST.Driver { return two }).Name("two")
	}).RunTest(t, func(*serverSet) {
		waitHTTP(t, http.MethodGet, "http://"+addr+"/which")
		if !one.ran.Load() {
			t.Fatal("the selected Driver (one) did not run")
		}
		if two.ran.Load() {
			t.Fatal("the unselected Driver (two) ran")
		}
	})
}
