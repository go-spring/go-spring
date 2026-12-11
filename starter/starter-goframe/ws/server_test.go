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
	"net"
	"testing"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gorilla/websocket"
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

var _ gs.ReadySignal = firedSignal{}

// freeAddr grabs an ephemeral port the server can bind.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// TestServerEcho starts a real ghttp server on an ephemeral port with an
// upgrade route bound through the hook and checks a gorilla client echoes one
// frame.
func TestServerEcho(t *testing.T) {
	addr := freeAddr(t)
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "test", Config{Addr: addr})
	assert.That(t, err).Nil()
	func(s *ghttp.Server) {
		s.BindHandler("/echo", func(r *ghttp.Request) {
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
	}(svr.WS())
	assert.That(t, err).Nil()

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	defer func() {
		_ = svr.Stop(context.Background())
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("server did not stop")
		}
	}()

	// Wait for the listener to come up so a "connection refused" is never
	// mistaken for a handshake failure.
	for range 100 {
		c, derr := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if derr == nil {
			_ = c.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	conn, _, err := websocket.DefaultDialer.Dial("ws://"+addr+"/echo", nil)
	assert.That(t, err).Nil()
	defer conn.Close()
	assert.That(t, conn.WriteMessage(websocket.TextMessage, []byte("ping"))).Nil()
	_, data, err := conn.ReadMessage()
	assert.That(t, err).Nil()
	assert.String(t, string(data)).Equal("ping")
}
