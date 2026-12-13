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

// Command example-per-server shows the PER-SERVER registration shape for the
// kratos-transport WebSocket starter: two instances, each selecting its own
// NAMED RegisterFunc bean via ${register-func}. Each bean answers the tag
// message with its instance tag, so the client can prove which bean each
// instance ran.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gorilla/websocket"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

// tagMessageType is the application-defined frame discriminator both sides
// agree on out of band.
const tagMessageType kws.NetMessageType = 1

func init() {
	gs.Provide(func() StarterKratosWS.RegisterFunc {
		return func(_ string, s *StarterKratosWS.Server) error {
			registerTag(s.WS(), "api")
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterKratosWS.RegisterFunc {
		return func(_ string, s *StarterKratosWS.Server) error {
			registerTag(s.WS(), "admin")
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

// registerTag binds tagMessageType to a handler that replies with the instance
// tag on the same session.
func registerTag(ws *kws.Server, tag string) {
	kws.RegisterServerMessageHandler(ws, tagMessageType,
		func(sessionID kws.SessionID, _ *map[string]string) error {
			return ws.SendMessage(sessionID, tagMessageType, &map[string]string{"message": tag})
		})
}

const (
	apiURL   = "ws://127.0.0.1:18071/api"
	adminURL = "ws://127.0.0.1:18072/admin"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "websocat ws://127.0.0.1:18071/   # send a framed tag message")
}

func runTest() {
	assertTag(apiURL, "api")
	assertTag(adminURL, "admin")
}

// assertTag sends one framed tag message and checks the reply carries the
// instance tag.
func assertTag(url, want string) {
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		fail("dial %s: %v", url, err)
	}
	defer conn.Close()

	payload, err := json.Marshal(map[string]string{"message": "who"})
	if err != nil {
		fail("marshal: %v", err)
	}
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame[:4], uint32(tagMessageType))
	copy(frame[4:], payload)
	if err := conn.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		fail("write %s: %v", url, err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		fail("read %s: %v", url, err)
	}
	if len(data) < 4 {
		fail("short frame from %s", url)
	}
	var reply map[string]string
	if err := json.Unmarshal(data[4:], &reply); err != nil {
		fail("unmarshal from %s: %v", url, err)
	}
	if got := reply["message"]; got != want {
		fail("%s answered %q, want %q (wrong RegisterFunc bean selected)", url, got, want)
	}
	fmt.Printf("%s -> %s\n", url, want)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
