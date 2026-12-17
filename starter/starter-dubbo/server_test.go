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

package StarterDubbo

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"go-spring.org/spring/gs"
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

// TestNewServerAddrRejected: a malformed address fails at construction, naming
// the addr key. The full input matrix lives in TestServerProtocolAddrRejected;
// this checks that newServer surfaces it.
func TestNewServerAddrRejected(t *testing.T) {
	_, err := (&Assembly{b: &instanceBundle{ins: testInstance(t)}}).NewServer("api", ServerConfig{Addr: "127.0.0.1", Protocol: "tri"})
	assert.Error(t, err).Matches("addr")
}

// TestNewServerDispatch: the gs entry hands the injected Driver the entry's
// name and config and returns the Driver's server; a nil return and a Driver
// error are construction errors.
func TestNewServerDispatch(t *testing.T) {
	var gotName string
	d := driverFunc(func(_ context.Context, name string, c ServerConfig) (*Server, error) {
		gotName = name
		return &Server{}, nil
	})
	s, err := newServer(&gs.ContextProvider{Context: context.Background()}, "api", ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"}, d)
	assert.That(t, err).Nil()
	assert.That(t, s).NotNil()
	assert.String(t, gotName).Equal("api")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, "api", ServerConfig{}, driverFunc(func(context.Context, string, ServerConfig) (*Server, error) {
		return nil, nil
	}))
	assert.Error(t, err).Matches("nil server")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, "api", ServerConfig{}, driverFunc(func(context.Context, string, ServerConfig) (*Server, error) {
		return nil, errors.New("boom")
	}))
	assert.Error(t, err).Matches("boom")
}

// driverFunc adapts a function to the Driver interface for tests.
type driverFunc func(ctx context.Context, name string, c ServerConfig) (*Server, error)

func (f driverFunc) CreateServer(ctx context.Context, name string, c ServerConfig) (*Server, error) {
	return f(ctx, name, c)
}

// TestServerRunStop verifies the lifecycle skeleton: Serve listens on the
// configured address, Run keeps running after the listener is up, and Stop
// makes Run return nil. The end-to-end RPC call lives in the examples, which
// own generated stubs.
func TestServerRunStop(t *testing.T) {
	addr := freeAddr(t)
	svr, err := (&Assembly{b: &instanceBundle{ins: testInstance(t)}}).NewServer("test", ServerConfig{Addr: addr, Protocol: "tri"})
	assert.That(t, err).Nil()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = svr.Stop(context.Background()) }) }
	defer stop()

	// Serve binds the listener in its own goroutine; wait for it.
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("dubbo server never listened on %s", addr)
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
