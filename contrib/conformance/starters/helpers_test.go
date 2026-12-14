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
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"go-spring.org/spring/gs"
)

// serverSet is the autowire target that makes RunTest start every gs.Server the
// application contributes. The suite never inspects it; it is the price of
// driving the real Go-Spring lifecycle instead of a hand-built server.
type serverSet struct {
	Servers []gs.Server `autowire:"?"`
}

// freeAddr grabs an ephemeral port the test can hand to a server.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close ephemeral listener: %v", err)
	}
	return addr
}

// waitTCP blocks until addr accepts a connection, bounded to 5s.
func waitTCP(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never accepted connections: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// assertNotListening fails when addr accepts connections. The suite uses it to
// prove that the native config file's endpoint is not the one served.
func assertNotListening(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("%s accepts connections, but the entry's addr should own the endpoint", addr)
	}
}

// httpStatus performs one HTTP request and returns the status code. The body is
// consumed and closed so the connection can be reused.
func httpStatus(method, url, body string) (int, error) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// waitHTTP polls an endpoint until it answers, ignoring the status so a route
// returning a non-200 can still signal readiness.
func waitHTTP(t *testing.T, method, url string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := httpStatus(method, url, ""); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s %s never answered", method, url)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
