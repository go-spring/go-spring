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

package StarterHertz

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

var _ gs.ReadySignal = firedSignal{}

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

// pingRoute mounts the one route the lifecycle tests call.
func pingRoute(_ string, s *Server) error {
	s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.String(http.StatusOK, "pong")
	})
	return nil
}

// TestNewServerMountsRoutes: the register function runs at construction on the
// engine the standard assembly built, with the instance name it was handed.
func TestNewServerMountsRoutes(t *testing.T) {
	svr, err := NewServer("api", Config{Addr: "127.0.0.1:0"}, func(name string, s *Server) error {
		s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) {
			c.String(http.StatusOK, "pong/"+name)
		})
		return nil
	})
	assert.That(t, err).Nil()
	w := ut.PerformRequest(svr.Hertz().Engine, http.MethodGet, "/ping", nil)
	assert.String(t, w.Body.String()).Equal("pong/api")
}

// TestNewServerRegisterError: a failing RegisterFunc is a construction error,
// so a broken registration stops startup instead of surfacing on the first
// request.
func TestNewServerRegisterError(t *testing.T) {
	_, err := NewServer("api", Config{Addr: "127.0.0.1:0"}, func(string, *Server) error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("register routes")
}

// TestServerRunAddrRejected: the engine binds its port inside Run, not at
// construction, and reports an address it cannot listen on by panicking rather
// than by returning an error — a port another listener already holds is the
// case an application actually hits. Go-Spring's runtime recovers a server
// panic and shuts the application down, so the effect is a failed startup; the
// test pins the mechanism so a hertz upgrade that turns it into an error is
// noticed.
func TestServerRunAddrRejected(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	defer ln.Close()

	svr, err := NewServer("busy", Config{Addr: addr}, pingRoute)
	assert.That(t, err).Nil()

	panicked := make(chan any, 1)
	go func() {
		defer func() { panicked <- recover() }()
		_ = svr.Run(context.Background(), firedSignal{})
	}()
	select {
	case r := <-panicked:
		assert.That(t, r).NotNil()
		assert.Error(t, errors.New(fmt.Sprint(r))).Matches("address already in use")
	case <-time.After(10 * time.Second):
		t.Fatal("Run neither panicked nor returned on a busy port")
	}
}

// TestServerRunStop verifies the lifecycle skeleton: Run binds the configured
// address and serves, keeps running while serving, and Stop makes Run return
// nil. The routes an application mounts are covered by TestNewServerMountsRoutes.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr, err := NewServer("test", Config{Addr: addr}, pingRoute)
	assert.That(t, err).Nil()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = svr.Stop(context.Background()) }) }
	defer stop()

	// The engine binds the listener in its own goroutine; wait for it.
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("hertz server never listened on %s", addr)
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
