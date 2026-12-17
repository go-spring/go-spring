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

	"go-spring.org/stdlib/testing/assert"
)

// TestMultipleEntriesServe starts two configured instances on real ephemeral
// ports, each built the way a named Driver bean builds (the standard assembly, then its own routes), and proves each
// instance serves the routes its own bean mounted.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	api, err := buildServer("api", Config{Addr: apiAddr}, func(_ string, s *Server) error {
		s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("api"))
		})
		return nil
	})
	assert.That(t, err).Nil()
	admin, err := buildServer("admin", Config{Addr: adminAddr}, func(_ string, s *Server) error {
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

// buildServer is what a Driver does, for the tests: the standard assembly from
// DefaultDriver, then a register closure mounting on it.
func buildServer(name string, c Config, r func(string, *Server) error) (*Server, error) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), name, c)
	if err != nil {
		return nil, err
	}
	if err := r(name, s); err != nil {
		return nil, err
	}
	return s, nil
}
