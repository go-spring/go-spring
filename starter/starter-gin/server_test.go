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

package StarterGin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/stdlib/testing/assert"
)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// freeAddr asks the kernel for a port that is free right now.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()
	return addr
}

// TestNewServerMountsRoutes: the register function runs at construction on the
// engine the standard assembly built, with the instance name it was handed.
func TestNewServerMountsRoutes(t *testing.T) {
	svr, err := NewServer("api", Config{Addr: "127.0.0.1:0"}, func(name string, s *Server) error {
		assert.String(t, name).Equal("api")
		s.Engine().GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong/"+name) })
		return nil
	})
	assert.That(t, err).Nil()
	w := httptest.NewRecorder()
	svr.Engine().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.String(t, w.Body.String()).Equal("pong/api")
}

// TestNewServerRegisterError: a failing RegisterFunc is a construction error,
// so a broken registration stops startup instead of surfacing on the first
// request.
func TestNewServerRegisterError(t *testing.T) {
	_, err := NewServer("api", Config{Addr: freeAddr(t)}, func(string, *Server) error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("register routes")
}

// TestNewServerAddrRejected: a malformed address fails when Run binds the
// listener, naming the addr, instead of serving on an endpoint nobody
// configured.
func TestNewServerAddrRejected(t *testing.T) {
	svr, err := NewServer("api", Config{Addr: "127.0.0.1"}, func(string, *Server) error {
		return nil
	})
	assert.That(t, err).Nil()
	assert.Error(t, svr.Run(context.Background(), firedSignal{})).Matches("addr")
}

// TestServerRunStop verifies the lifecycle skeleton: Serve listens on the
// configured address, Run keeps running after the listener is up, and Stop
// makes Run return nil. The end-to-end request walk lives in the examples.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr, err := NewServer("test", Config{Addr: addr}, func(string, *Server) error {
		return nil
	})
	assert.That(t, err).Nil()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = svr.Stop(context.Background()) }) }
	defer stop()

	// Run binds the listener before it blocks on the readiness signal; wait
	// until it accepts connections.
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("gin server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}

	select {
	case err := <-done:
		t.Fatalf("Run returned before Stop: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}
