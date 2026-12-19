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

// Command example is the basic kratos-transport WebSocket example: one
// configured server and one Server bean that binds a message handler on the
// native server through the instance's WS field. Frames are binary and
// symmetric: <4-byte little-endian uint32 messageType><JSON payload>. The app
// self-asserts with a gorilla client and exits non-zero on failure.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gorilla/websocket"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

const (
	url       = "ws://127.0.0.1:18301/ws"
	msgType   = kws.NetMessageType(1)
	serverTag = "ws-basic"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.kratos-ws.api).
	gs.Provide(func() StarterKratosWS.Server { return apiServer{} }).Name("api")
}

// apiServer binds this example's message handler on a server built by
// NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, _ string, config StarterKratosWS.Config, _ *inbound.Runtime) (*StarterKratosWS.Instance, error) {
	s, err := StarterKratosWS.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// WebSocket is message-typed, not RPC-typed: the handler replies
	// asynchronously over the same session.
	kws.RegisterServerMessageHandler(s.WS, msgType,
		func(sessionID kws.SessionID, req *map[string]string) error {
			return s.WS.SendMessage(sessionID, msgType, &map[string]string{
				"message": serverTag,
				"echo":    (*req)["message"],
			})
		})
	return s, nil
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "websocat ws://127.0.0.1:18301/ws   # send a framed tag message")
}

func runTest() {
	var conn *websocket.Conn
	var err error
	for start := time.Now(); ; {
		conn, _, err = websocket.DefaultDialer.Dial(url, nil)
		if err == nil || time.Since(start) > 8*time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		smoke.Fail("dial %s: %v", url, err)
	}
	defer conn.Close()

	payload, err := json.Marshal(map[string]string{"message": "ping"})
	if err != nil {
		smoke.Fail("marshal: %v", err)
	}
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame[:4], uint32(msgType))
	copy(frame[4:], payload)
	if err := conn.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		smoke.Fail("write: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		smoke.Fail("read: %v", err)
	}
	if len(data) < 4 {
		smoke.Fail("short frame: %d bytes", len(data))
	}
	if got := binary.LittleEndian.Uint32(data[:4]); got != uint32(msgType) {
		smoke.Fail("frame type: got %d want %d", got, msgType)
	}
	var reply map[string]string
	if err := json.Unmarshal(data[4:], &reply); err != nil {
		smoke.Fail("unmarshal: %v", err)
	}
	if reply["message"] != serverTag || reply["echo"] != "ping" {
		smoke.Fail("reply: %v", reply)
	}
	fmt.Printf("reply: %v\n", reply)

	fmt.Println("SMOKE OK")
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
