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
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewInstance checks the returned instance: the configured address, a
// native transport server that accepts a route, and the kratos.App that
// carries the configured service name. The kratos name default belongs to
// binding, so the test sets it.
func TestNewInstance(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:0")
	cfg.Name = "demo"
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	assert.String(t, instance.Addr).Equal("127.0.0.1:0")
	assert.That(t, instance.HTTP).NotNil()
	assert.That(t, instance.App).NotNil()
	assert.String(t, instance.App.Name()).Equal("demo")
	instance.HTTP.HandlePrefix("/hello", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
}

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

// TestServerStarterRunStop checks that Run serves a mounted route to a real
// client and that Stop returns Run to nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(newTestConfig(addr))
	assert.That(t, err).Nil()
	instance.HTTP.HandlePrefix("/hello", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("Hello World!"))
	}))
	server := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	// kratos binds the listener inside app.Run; retry until it answers.
	var resp *http.Response
	var body []byte
	for range 100 {
		resp, err = http.Get("http://" + addr + "/hello") //nolint:gosec // the test dials its own server
		if err == nil {
			body, err = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.String(t, string(body)).Equal("Hello World!")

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
