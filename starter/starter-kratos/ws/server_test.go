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
	"net"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewInstance checks the returned instance: the configured address, a
// native transport server that accepts a message handler, and the kratos.App
// that carries the configured service name.
func TestNewInstance(t *testing.T) {
	// kratos-transport registers the upgrade path on the process-global mux,
	// so a server that is never served still takes its own path.
	cfg := newTestConfig("127.0.0.1:0")
	cfg.Name = "demo"
	cfg.Path = "/construct"
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	assert.String(t, instance.Addr).Equal("127.0.0.1:0")
	assert.That(t, instance.WS).NotNil()
	assert.That(t, instance.App).NotNil()
	assert.String(t, instance.App.Name()).Equal("demo")
	kws.RegisterServerMessageHandler(instance.WS, echoMessageType,
		func(kws.SessionID, *map[string]string) error { return nil })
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

const echoMessageType kws.NetMessageType = 1

// TestServerStarterRunStop checks that Run echoes a frame through a bound
// message handler to a real client and that Stop returns Run to nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(newTestConfig(addr))
	assert.That(t, err).Nil()
	ws := instance.WS
	// WebSocket is message-typed, not RPC-typed: the handler replies
	// asynchronously over the same session via ws.SendMessage.
	kws.RegisterServerMessageHandler(ws, echoMessageType,
		func(sessionID kws.SessionID, req *map[string]string) error {
			return ws.SendMessage(sessionID, echoMessageType, req)
		})
	server := NewServerStarter("test", instance)

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { _ = server.Stop(context.Background()) }) }
	defer stop()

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
