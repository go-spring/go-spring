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
package StarterKratosWS

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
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

const echoMessageType kws.NetMessageType = 1

// TestServerEcho starts a real kratos-transport WebSocket server on an
// ephemeral port with a message handler bound through the hook and checks a
// gorilla client gets one binary frame echoed back.
func TestServerEcho(t *testing.T) {
	addr := freeAddr(t)
	svr, err := NewServer(Config{Addr: addr}, func(ws *kws.Server) error {
		// WebSocket is message-typed, not RPC-typed: the handler replies
		// asynchronously over the same session via ws.SendMessage.
		kws.RegisterServerMessageHandler(ws, echoMessageType,
			func(sessionID kws.SessionID, req *map[string]string) error {
				return ws.SendMessage(sessionID, echoMessageType, req)
			})
		return nil
	})
	assert.That(t, err).Nil()
	assert.That(t, svr.app).NotNil()

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	defer func() {
		_ = svr.Stop(context.Background())
		select {
		case err := <-done:
			assert.That(t, err).Nil()
		case <-time.After(5 * time.Second):
			t.Fatal("server did not stop")
		}
	}()

	// kratos binds the listener inside app.Run; retry until the upgrade
	// succeeds.
	var conn *websocket.Conn
	for range 100 {
		conn, _, err = websocket.DefaultDialer.Dial("ws://"+addr+"/", nil)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	defer conn.Close()

	// Binary frames: <uint32 LE type><JSON payload>.
	payload, err := json.Marshal(map[string]string{"message": "ping"})
	assert.That(t, err).Nil()
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame[:4], uint32(echoMessageType))
	copy(frame[4:], payload)
	assert.That(t, conn.WriteMessage(websocket.BinaryMessage, frame)).Nil()

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	assert.That(t, err).Nil()
	assert.That(t, len(data) >= 4).True()
	assert.Number(t, binary.LittleEndian.Uint32(data[:4])).Equal(uint32(echoMessageType))
	var reply map[string]string
	assert.That(t, json.Unmarshal(data[4:], &reply)).Nil()
	assert.String(t, reply["message"]).Equal("ping")
}

// TestNewServerRegisterError: a failing hook fails at construction. The path
// differs from the echo test's because kratos-transport registers its upgrade
// route on http.DefaultServeMux, which panics on a duplicate pattern.
func TestNewServerRegisterError(t *testing.T) {
	_, err := NewServer(Config{Addr: "127.0.0.1:0", Path: "/register-error"}, func(ws *kws.Server) error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("register kratos ws service")
}
