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
package StarterKratosHTTP

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestServerBeanRequiresRegisterFunc: a configured entry with no RegisterFunc
// bean is a wiring error. The starter no longer skips such a server silently.
func TestServerBeanRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-http.api.addr", "127.0.0.1:0")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestServerBeanWired: with a RegisterFunc bean the entry produces one server
// bean, so a process that configures servers and mounts routes wires.
func TestServerBeanWired(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-http.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanNamedRegisterFunc: an entry's ${register-func} key names the
// bean it uses, so two named beans coexist without ambiguity. Naming a bean
// that does not exist fails loud, and leaving the key empty while two beans
// exist is an ambiguity error.
func TestServerBeanNamedRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-http.api.addr", "127.0.0.1:0")
		app.Property("spring.kratos-http.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-http.api.addr", "127.0.0.1:0")
		app.Property("spring.kratos-http.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-http.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.Error(t, err)
}

// TestMultipleEntriesServe starts two configured instances on real ephemeral
// ports, each selecting its own named RegisterFunc bean, and proves each
// instance serves the routes its own bean mounted.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	api, err := NewServer("api", Config{Addr: apiAddr}, noopOptions, func(_ string, s *Server) error {
		s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("api"))
		})
		return nil
	})
	assert.That(t, err).Nil()
	admin, err := NewServer("admin", Config{Addr: adminAddr}, noopOptions, func(_ string, s *Server) error {
		s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("admin"))
		})
		return nil
	})
	assert.That(t, err).Nil()

	stop := startAll(t, api, admin)
	defer stop()

	assertBodyAt(t, "http://"+apiAddr+"/whoami", "api")
	assertBodyAt(t, "http://"+adminAddr+"/whoami", "admin")
}

func startAll(t *testing.T, servers ...*Server) func() {
	t.Helper()
	done := make([]chan error, len(servers))
	for i, s := range servers {
		done[i] = make(chan error, 1)
		go func(ch chan error, s *Server) { ch <- s.Run(context.Background(), firedSignal{}) }(done[i], s)
	}
	return func() {
		for _, s := range servers {
			_ = s.Stop(context.Background())
		}
		for _, ch := range done {
			select {
			case err := <-ch:
				assert.That(t, err).Nil()
			case <-time.After(5 * time.Second):
				t.Fatal("server did not stop")
			}
		}
	}
}

func assertBodyAt(t *testing.T, url, want string) {
	t.Helper()
	var body []byte
	for start := time.Now(); ; {
		resp, err := http.Get(url) //nolint:gosec // the test dials its own server
		if err == nil {
			body, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("GET %s: %v", url, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.String(t, string(body)).Equal(want)
}
