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
// WebSocket starter: two instances, each selecting its own NAMED RegisterFunc
// bean via ${register-func}. On connect each handler writes its instance tag,
// so the client can prove which bean served it.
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
	gs.Provide(func() StarterGoFrameWS.RegisterFunc {
		return func(_ string, s *StarterGoFrameWS.Server) error {
			s.WS().BindHandler("/tag", tagHandler("api"))
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterGoFrameWS.RegisterFunc {
		return func(_ string, s *StarterGoFrameWS.Server) error {
			s.WS().BindHandler("/tag", tagHandler("admin"))
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

// tagHandler upgrades to WebSocket and sends the instance tag once.
func tagHandler(tag string) func(*ghttp.Request) {
	return func(r *ghttp.Request) {
		ws, err := r.WebSocket()
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ws.WriteMessage(websocket.TextMessage, []byte(tag))
	}
}

const (
	apiURL   = "ws://127.0.0.1:18021/tag"
	adminURL = "ws://127.0.0.1:18022/tag"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "websocat ws://127.0.0.1:18021/tag ; websocat ws://127.0.0.1:18022/tag")
}

func runTest() {
	assertTag(apiURL, "api")
	assertTag(adminURL, "admin")
}

func assertTag(url, want string) {
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		fail("dial %s: %v", url, err)
	}
	defer conn.Close()
	_, data, err := conn.ReadMessage()
	if err != nil {
		fail("read %s: %v", url, err)
	}
	if got := string(data); got != want {
		fail("%s sent %q, want %q (wrong RegisterFunc bean selected)", url, got, want)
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
