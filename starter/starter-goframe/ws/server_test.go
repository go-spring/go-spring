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

package StarterGoFrameWS

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gorilla/websocket"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewInstance checks the returned instance: the native server carries the
// configured name and address.
func TestNewInstance(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:8002")
	cfg.Name = uniqueName()
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	assert.That(t, instance.WS).NotNil()
	assert.String(t, instance.Addr).Equal("127.0.0.1:8002")
	assert.String(t, instance.WS.GetName()).Equal(cfg.Name)
	assert.String(t, instance.WS.GetListenedAddress()).Equal("127.0.0.1:8002")
}

// TestServerStarterRunStop checks that Run serves an echo route bound on the
// native server and returns nil once Stop has shut it down.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	cfg := newTestConfig(addr)
	cfg.Name = uniqueName()
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	instance.WS.BindHandler("/echo", func(r *ghttp.Request) {
		ws, err := r.WebSocket()
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			msgType, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if err := ws.WriteMessage(msgType, data); err != nil {
				return
			}
		}
	})
	server := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

	waitListening(t, addr)

	conn, _, err := websocket.DefaultDialer.Dial("ws://"+addr+"/echo", nil)
	assert.That(t, err).Nil()
	defer conn.Close()
	assert.That(t, conn.WriteMessage(websocket.TextMessage, []byte("ping"))).Nil()
	_, data, err := conn.ReadMessage()
	assert.That(t, err).Nil()
	assert.String(t, string(data)).Equal("ping")

	stop()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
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

// serverSeq numbers the native servers the tests build. goframe keeps its
// servers in one process-wide named registry, so every test server needs a
// name of its own.
var serverSeq atomic.Int64

// uniqueName returns a server name no earlier test has used.
func uniqueName() string {
	return fmt.Sprintf("goframe-ws-test-%d", serverSeq.Add(1))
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

// waitListening blocks until addr accepts a TCP connection. ghttp binds its
// listener inside Start, which runs in a background goroutine, so this is how
// a test knows the server is up without touching ServerStarter internals.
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
			t.Fatalf("goframe ws server never listened on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
