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

// Command example is the goframe/ws example: one configured instance whose
// WebSocket routes are mounted by a Server bean.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gorilla/websocket"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.goframe-ws.api).
	gs.Provide(func() StarterGoFrameWS.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameWS.Config,
	runtime *inbound.Runtime) (*StarterGoFrameWS.Instance, error) {
	s, err := StarterGoFrameWS.NewInstance(config)
	if err != nil {
		return nil, err
	}
	register(s.WS)
	return s, nil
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
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "websocat ws://127.0.0.1:18002/echo   # type a message, get it echoed back")

	smoke.AssertPortClosed("127.0.0.1:18002")
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

const appURL = "ws://127.0.0.1:18002/echo"

// runTest echoes frames through the example's route; fail exits non-zero.
func runTest() {
	conn, _, err := websocket.DefaultDialer.Dial(appURL, nil)
	if err != nil {
		smoke.Fail("dial failed: %v", err)
	}
	defer conn.Close()

	// Two frames in a row: the connection stays open and echoes each one.
	for _, want := range []string{"ping", "pong"} {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(want)); err != nil {
			smoke.Fail("write %s: %v", want, err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			smoke.Fail("read %s: %v", want, err)
		}
		if got := string(data); got != want {
			smoke.Fail("unexpected echo: got %q want %q", got, want)
		}
	}
	fmt.Println("echoed two frames on one connection")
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
