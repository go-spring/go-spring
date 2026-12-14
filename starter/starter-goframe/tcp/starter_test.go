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

package StarterGoFrameTCP

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestRequiresRegisterFunc: a configured entry with no RegisterFunc bean is a
// wiring error. The starter does not skip such a server silently.
func TestRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-tcp.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-tcp.api.name", "requires-rf")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestNamedRegisterFuncSelection: when several RegisterFunc beans exist, the
// entry's ${register-func} key selects one explicitly; naming a bean that does
// not exist fails loud.
func TestNamedRegisterFuncSelection(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-tcp.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-tcp.api.name", "selected-api")
		app.Property("spring.goframe-tcp.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-tcp.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-tcp.api.name", "missing-api")
		app.Property("spring.goframe-tcp.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

// TestMultipleEntriesServe: two configured entries become two server beans and
// both accept connections on their own ephemeral port, each through the same
// RegisterFunc dispatcher.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.goframe-tcp.api.addr", apiAddr)
		app.Property("spring.goframe-tcp.api.name", "multiple-api")
		app.Property("spring.goframe-tcp.admin.addr", adminAddr)
		app.Property("spring.goframe-tcp.admin.name", "multiple-admin")
		app.Provide(func() RegisterFunc {
			return func(name string, s *Server) error {
				s.TCP().SetHandler(func(conn *gtcp.Conn) {
					defer conn.Close()
					_, _ = conn.Write([]byte(name + "\n"))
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

		assertTag(t, apiAddr, "api")
		assertTag(t, adminAddr, "admin")
	})
}

// assertTag polls until the listener answers and requires the entry's tag.
func assertTag(t *testing.T, addr, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			line, rerr := bufio.NewReader(conn).ReadString('\n')
			_ = conn.Close()
			assert.That(t, rerr).Nil()
			assert.String(t, strings.TrimSpace(line)).Equal(want)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server on %s never accepted: %v", addr, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
