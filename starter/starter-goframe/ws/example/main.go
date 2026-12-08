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

// Command example is starter-goframe/ws's example: the application exports
// the server itself and binds its upgrade route through the ServiceRegister
// it passes to StarterGoFrameWS.NewServer. The component ships no middleware,
// so the /echo route below is the application's own. The app self-asserts a
// real WebSocket frame round-trip and exits non-zero on failure.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gorilla/websocket"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The component registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.ws.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.ws.server.addr"))
}

// NewServer builds the server from ${spring.goframe.ws.server} and binds the
// example's upgrade route.
func NewServer(cfg StarterGoFrameWS.Config) (*StarterGoFrameWS.Server, error) {
	return StarterGoFrameWS.NewServer(cfg, register)
}

// register binds /echo onto the raw *ghttp.Server. The handler upgrades the
// connection to WebSocket and echoes frames back.
func register(s *ghttp.Server) {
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
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "websocat ws://127.0.0.1:8002/echo   # type a message, get it echoed back")
}

const appURL = "ws://127.0.0.1:8002/echo"

// runTest echoes one frame through the example's route; fail exits non-zero.
func runTest() {
	conn, _, err := websocket.DefaultDialer.Dial(appURL, nil)
	if err != nil {
		fail("dial failed: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		fail("write failed: %v", err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		fail("read failed: %v", err)
	}
	fmt.Println("Response from server:", string(data))
	if string(data) != "ping" {
		fail("unexpected echo: got %q want %q", string(data), "ping")
	}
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
