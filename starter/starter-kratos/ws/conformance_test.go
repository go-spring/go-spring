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
	"testing"
	"time"

	"github.com/gorilla/websocket"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	"go-spring.org/stdlib/testing/assert"
)

const conformanceMessageType kws.NetMessageType = 1

// TestMultipleEntriesServe starts two configured instances on real ephemeral
// ports, each built the way a named Driver bean builds (the standard assembly, then its own routes), and proves each
// replies with its own tag.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	// kratos-transport registers its upgrade handler on the process-global
	// default mux, so two WebSocket servers in one process must use distinct
	// paths even when they listen on different addresses.
	api, err := buildServer("api", Config{Addr: apiAddr, Path: "/api"}, tagRegister("api"))
	assert.That(t, err).Nil()
	admin, err := buildServer("admin", Config{Addr: adminAddr, Path: "/admin"}, tagRegister("admin"))
	assert.That(t, err).Nil()

	stop := startAll(t, api, admin)
	defer stop()

	assertTagAt(t, apiAddr, "/api", "api")
	assertTagAt(t, adminAddr, "/admin", "admin")
}

// tagRegister binds the tag frame type to a handler replying with tag.
func tagRegister(tag string) func(string, *Server) error {
	return func(_ string, s *Server) error {
		ws := s.WS()
		kws.RegisterServerMessageHandler(ws, conformanceMessageType,
			func(sessionID kws.SessionID, _ *map[string]string) error {
				return ws.SendMessage(sessionID, conformanceMessageType, &map[string]string{"message": tag})
			})
		return nil
	}
}

func startAll(t *testing.T, servers ...*Server) func() {
	t.Helper()
	done := make([]chan error, len(servers))
	for i, s := range servers {
		done[i] = make(chan error, 1)
		go func(ch chan error, s *Server) { ch <- s.Run(context.Background(), firedSignal{}) }(done[i], s)
	}
	return func() {
		for _, s := range servers {
			_ = s.Stop(context.Background())
		}
		for _, ch := range done {
			select {
			case err := <-ch:
				assert.That(t, err).Nil()
			case <-time.After(5 * time.Second):
				t.Fatal("server did not stop")
			}
		}
	}
}

func assertTagAt(t *testing.T, addr, path, want string) {
	t.Helper()
	var conn *websocket.Conn
	var err error
	for start := time.Now(); ; {
		conn, _, err = websocket.DefaultDialer.Dial("ws://"+addr+path, nil)
		if err == nil || time.Since(start) > 5*time.Second {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	defer conn.Close()

	payload, err := json.Marshal(map[string]string{"message": "who"})
	assert.That(t, err).Nil()
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame[:4], uint32(conformanceMessageType))
	copy(frame[4:], payload)
	assert.That(t, conn.WriteMessage(websocket.BinaryMessage, frame)).Nil()

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	assert.That(t, err).Nil()
	assert.That(t, len(data) >= 4).True()
	var reply map[string]string
	assert.That(t, json.Unmarshal(data[4:], &reply)).Nil()
	assert.String(t, reply["message"]).Equal(want)
}

// buildServer is what a Driver does, for the tests: the standard assembly from
// DefaultDriver, then a register closure mounting on it.
func buildServer(name string, c Config, r func(string, *Server) error) (*Server, error) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), name, c)
	if err != nil {
		return nil, err
	}
	if err := r(name, s); err != nil {
		return nil, err
	}
	return s, nil
}
