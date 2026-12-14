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

package StarterGoFrameWS

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestRequiresRegisterFunc: a configured entry with no RegisterFunc bean is a
// wiring error. The starter does not skip such a server silently.
func TestRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-ws.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-ws.api.name", "requires-rf")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestNamedRegisterFuncSelection: when several RegisterFunc beans exist, the
// entry's ${register-func} key selects one explicitly; naming a bean that does
// not exist fails loud.
func TestNamedRegisterFuncSelection(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-ws.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-ws.api.name", "selected-api")
		app.Property("spring.goframe-ws.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-ws.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-ws.api.name", "missing-api")
		app.Property("spring.goframe-ws.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

// TestMultipleEntriesServe: two configured entries become two server beans and
// both serve on their own ephemeral port. The underlying server is ghttp, so a
// plain handler proves the wiring without opening a WebSocket.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.goframe-ws.api.addr", apiAddr)
		app.Property("spring.goframe-ws.api.name", "multiple-api")
		app.Property("spring.goframe-ws.admin.addr", adminAddr)
		app.Property("spring.goframe-ws.admin.name", "multiple-admin")
		app.Provide(func() RegisterFunc {
			return func(name string, s *Server) error {
				s.WS().BindHandler("/whoami", func(r *ghttp.Request) {
					r.Response.Write(name)
				})
				return nil
			}
		})
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		servers := 0
		for _, sv := range s.Servers {
			if _, ok := sv.(*Server); ok {
				servers++
			}
		}
		assert.Number(t, servers).Equal(2)

		assertWhoami(t, apiAddr, "api")
		assertWhoami(t, adminAddr, "admin")
	})
}

// assertWhoami polls until the listener answers and requires the body the
// dispatcher wrote for that entry.
func assertWhoami(t *testing.T, addr, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/whoami") //nolint:gosec // the test dials its own server
		if err == nil {
			body, rerr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			assert.That(t, rerr).Nil()
			assert.String(t, string(body)).Equal(want)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server on %s never answered: %v", addr, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
