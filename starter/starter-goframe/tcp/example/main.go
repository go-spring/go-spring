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

// Command example is starter-goframe/tcp's example: the application exports
// the server itself and attaches its connection handler through the
// ServiceRegister it passes to StarterGoFrameTCP.NewServer. The component
// ships no handler and does no registration, so the line-echo handler below is
// the application's own. The app self-asserts a real TCP round-trip and exits
// non-zero on failure.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
)

func init() {
	// The component registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.tcp.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.tcp.server.addr"))
}

// NewServer builds the server from ${spring.goframe.tcp.server} and attaches
// the example's connection handler.
func NewServer(cfg StarterGoFrameTCP.Config) (*StarterGoFrameTCP.Server, error) {
	return StarterGoFrameTCP.NewServer(cfg, register)
}

// register attaches a line-echo handler onto the raw *gtcp.Server via
// SetHandler: every newline-terminated line is written back unchanged.
func register(s *gtcp.Server) {
	s.SetHandler(func(conn *gtcp.Conn) {
		defer conn.Close()
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				if _, werr := conn.Write(line); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	})
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "nc 127.0.0.1 8003   # type a line, get it echoed back")
}

const appAddr = "127.0.0.1:8003"

// runTest round-trips one line through the example's handler; fail exits
// non-zero.
func runTest() {
	conn, err := gtcp.NewConn(appAddr)
	if err != nil {
		fail("dial failed: %v", err)
	}
	defer conn.Close()

	if err := conn.Send([]byte("ping\n")); err != nil {
		fail("send failed: %v", err)
	}
	line, err := conn.RecvLine()
	if err != nil {
		fail("recv failed: %v", err)
	}
	msg := string(line)
	fmt.Println("Response from server:", msg)
	if msg != "ping" {
		fail("unexpected echo: got %q want %q", msg, "ping")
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
