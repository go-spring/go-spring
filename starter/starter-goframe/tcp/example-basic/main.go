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

// Command example is the goframe/tcp example: one configured instance,
// assembled through the Driver bean its ${driver} key names. The starter
// registers nothing, so the driver mounts what the example serves.
package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
)

func init() {
	gs.Provide(func() StarterGoFrameTCP.Driver { return apiDriver{} }).Name("apiDriver").Caller(1)
}

// apiDriver adds what the example serves to the standard assembly.
type apiDriver struct {
	StarterGoFrameTCP.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameTCP.Config) (*StarterGoFrameTCP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	register(svr.TCP())
	return svr, nil
}

// register attaches a line-echo handler onto the raw *gtcp.Server via
// SetHandler: every newline-terminated line is written back unchanged, except
// the reserved line "fail", which answers the business error.
func register(s *gtcp.Server) {
	s.SetHandler(func(conn *gtcp.Conn) {
		defer conn.Close()
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				reply := line
				if strings.TrimSpace(string(line)) == "fail" {
					reply = []byte("ERROR: refused\n")
				}
				if _, werr := conn.Write(reply); werr != nil {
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

	// RunSmoke returns after the container has shut down.
	assertPortClosed(appAddr)
	fmt.Println("listener is closed after shutdown")
}

const appAddr = "127.0.0.1:8003"

// runTest round-trips lines through the example's handler; fail exits
// non-zero.
func runTest() {
	conn, err := gtcp.NewConn(appAddr)
	if err != nil {
		fail("dial failed: %v", err)
	}
	defer conn.Close()

	// Two lines in one write: the same connection stays bidirectional and
	// each line comes back in order.
	if err := conn.Send([]byte("ping\npong\n")); err != nil {
		fail("send failed: %v", err)
	}
	for _, want := range []string{"ping", "pong"} {
		line, err := conn.RecvLine()
		if err != nil {
			fail("recv %s: %v", want, err)
		}
		if got := string(line); got != want {
			fail("unexpected echo: got %q want %q", got, want)
		}
	}
	fmt.Println("echoed two lines on one connection")

	// business error path.
	if err := conn.Send([]byte("fail\n")); err != nil {
		fail("send fail: %v", err)
	}
	line, err := conn.RecvLine()
	if err != nil {
		fail("recv error: %v", err)
	}
	if got := string(line); got != "ERROR: refused" {
		fail("unexpected error reply: got %q want %q", got, "ERROR: refused")
	}
	fmt.Println("business error:", string(line))
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", addr)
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
