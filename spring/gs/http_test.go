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

// Tests for http.go and ListenAndServe: the server's construction, its
// bind-before-ready / serve-after-ready / drain-on-Stop lifecycle, and
// ListenAndServe running it inside the application.

package gs

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-spring.org/spring/gs/internal/gs_app"
	"go-spring.org/stdlib/testing/assert"
)

// freeAddr asks the kernel for a port that is free right now.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()
	return addr
}

// waitForListen dials addr until a connection succeeds, which is when the
// server has bound it.
func waitForListen(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// get performs a GET on addr+path and returns the response body.
func get(t *testing.T, addr, path string) string {
	t.Helper()
	resp, err := http.Get("http://" + addr + path)
	assert.That(t, err).Nil()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.That(t, err).Nil()
	assert.Number(t, resp.StatusCode).Equal(http.StatusOK)
	return string(b)
}

// TestNewHTTPServer: a nil handler serves http.DefaultServeMux, a given one is
// kept as is, and the address and timeouts are those ListenAndServe promises.
func TestNewHTTPServer(t *testing.T) {
	s := newHTTPServer("127.0.0.1:0", nil)
	assert.That(t, s.addr).Equal("127.0.0.1:0")
	assert.That(t, s.svr.Addr).Equal("127.0.0.1:0")
	assert.That(t, s.svr.Handler).Equal(http.DefaultServeMux)
	assert.Number(t, s.svr.ReadTimeout).Equal(httpReadTimeout)
	assert.Number(t, s.svr.ReadHeaderTimeout).Equal(httpReadTimeout)
	assert.Number(t, s.svr.WriteTimeout).Equal(httpWriteTimeout)
	assert.Number(t, s.svr.IdleTimeout).Equal(httpIdleTimeout)

	// A given handler is the one served; a func value cannot be compared, so
	// the check goes through a request.
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
	rec := httptest.NewRecorder()
	newHTTPServer(":8080", h).svr.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.String(t, rec.Body.String()).Equal("pong")
}

// TestHTTPServerRunStop verifies the lifecycle contract: Run binds the address
// before the ready signal fires and keeps running, serves once the signal
// fires, and Stop makes Run return nil and releases the port.
func TestHTTPServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr := newHTTPServer(addr, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pong"))
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sig := gs_app.NewReadySignal()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, sig.Add()) }()

	// Bound, but not serving yet: Run is still waiting on the signal.
	waitForListen(t, addr)
	sig.Wait()
	select {
	case err := <-done:
		t.Fatalf("Run returned before the ready signal fired: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	sig.Close()
	assert.String(t, get(t, addr, "/ping")).Equal("pong")

	assert.That(t, svr.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
	_, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	assert.That(t, err).NotNil()
}

// TestListenAndServePortConflict runs the real ListenAndServe: it registers the
// server and runs the application like Run, so an address that cannot be bound
// fails startup, and the process exit is the one Run performs on a failed
// start.
func TestListenAndServePortConflict(t *testing.T) {
	resetStoppersForTest()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	defer ln.Close()

	var code int
	swapExit(t, func(c int) { code = c })
	Configure(func(g App) {
		g.Property("name", "listen-and-serve")
	}).ListenAndServe(ln.Addr().String(), nil)

	assert.Number(t, code).Equal(1)
}
