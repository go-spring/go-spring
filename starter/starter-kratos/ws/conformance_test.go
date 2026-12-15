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
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestServerBeanRequiresRegisterFunc: a configured entry with no RegisterFunc
// bean is a wiring error. The starter no longer skips such a server silently.
func TestServerBeanRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-ws.api.addr", "127.0.0.1:0")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestServerBeanWired: with a RegisterFunc bean the entry produces one server
// bean, so a process that configures servers and registers handlers wires.
func TestServerBeanWired(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-ws.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanNamedRegisterFunc: an entry's ${register-func} key names the
// bean it uses, so two named beans coexist without ambiguity. Naming a bean
// that does not exist fails loud, and leaving the key empty while two beans
// exist is an ambiguity error.
func TestServerBeanNamedRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-ws.api.addr", "127.0.0.1:0")
		app.Property("spring.kratos-ws.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-ws.api.addr", "127.0.0.1:0")
		app.Property("spring.kratos-ws.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-ws.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.Error(t, err)
}

const conformanceMessageType kws.NetMessageType = 1

// TestMultipleEntriesServe starts two configured instances on real ephemeral
// ports, each selecting its own named RegisterFunc bean, and proves each
// replies with its own tag.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	// kratos-transport registers its upgrade handler on the process-global
	// default mux, so two WebSocket servers in one process must use distinct
	// paths even when they listen on different addresses.
	api, err := NewServer("api", Config{Addr: apiAddr, Path: "/api"}, noopOptions, tagRegister("api"))
	assert.That(t, err).Nil()
	admin, err := NewServer("admin", Config{Addr: adminAddr, Path: "/admin"}, noopOptions, tagRegister("admin"))
	assert.That(t, err).Nil()

	stop := startAll(t, api, admin)
	defer stop()

	assertTagAt(t, apiAddr, "/api", "api")
	assertTagAt(t, adminAddr, "/admin", "admin")
}

// tagRegister binds the tag frame type to a handler replying with tag.
func tagRegister(tag string) RegisterFunc {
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
