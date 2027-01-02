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

// waitListening blocks until addr accepts a TCP connection; dubbo-go binds the
// listener in its own goroutine once Serve runs, so this is how a test knows
// the server is up without touching ServerStarter internals.
func waitListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("dubbo server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// testAssembly is the standard assembly on a fresh process-level instance from
// a minimal native config, the same bundle construction production uses.
func testAssembly(t *testing.T) *Assembly {
	t.Helper()
	path := writeNativeConfig(t, "dubbo:\n  application:\n    name: test-bundle\n")
	b, err := newInstanceBundle(GlobalConfig{ConfigFile: path})
	assert.That(t, err).Nil()
	return &Assembly{b: b}
}

// TestAssemblyNewServer checks the instance the standard assembly returns: the entry
// name and address, and a native server to register services on. A malformed
// address fails at construction, naming the addr key.
func TestAssemblyNewServer(t *testing.T) {
	instance, err := testAssembly(t).NewServer("api", ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"})
	assert.That(t, err).Nil()
	assert.String(t, instance.Name).Equal("api")
	assert.String(t, instance.Addr).Equal("127.0.0.1:20000")
	assert.That(t, instance.Native).NotNil()

	err = (ServerConfig{Addr: "127.0.0.1", Protocol: "tri"}).Validate()
	assert.Error(t, err).Matches("addr")
}

// TestServerStarterRunStop verifies the lifecycle skeleton: Serve listens on the
// configured address, Run keeps running after the listener is up, and Stop
// makes Run return nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := testAssembly(t).NewServer("test", ServerConfig{Addr: addr, Protocol: "tri"})
	assert.That(t, err).Nil()
	svr := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- svr.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = svr.Stop(context.Background()) }) }
	defer stop()

	waitListening(t, addr)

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
