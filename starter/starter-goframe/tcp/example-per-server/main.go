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
// raw-TCP starter: two instances, each selecting its own NAMED RegisterFunc
// bean via ${register-func}. Each handler writes its instance tag when a
// connection opens, so the client can prove which bean served it.
package main

import (
	"bufio"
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
	gs.Provide(func() StarterGoFrameTCP.RegisterFunc {
		return func(_ string, s *StarterGoFrameTCP.Server) error {
			s.TCP().SetHandler(tagHandler("api"))
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterGoFrameTCP.RegisterFunc {
		return func(_ string, s *StarterGoFrameTCP.Server) error {
			s.TCP().SetHandler(tagHandler("admin"))
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

// tagHandler writes the instance tag as one line, then closes the connection.
func tagHandler(tag string) func(*gtcp.Conn) {
	return func(conn *gtcp.Conn) {
		defer conn.Close()
		_, _ = conn.Write([]byte(tag + "\n"))
	}
}

const (
	apiAddr   = "127.0.0.1:18031"
	adminAddr = "127.0.0.1:18032"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "nc 127.0.0.1 18031 ; nc 127.0.0.1 18032")
}

func runTest() {
	assertTag(apiAddr, "api")
	assertTag(adminAddr, "admin")
}

func assertTag(addr, want string) {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		fail("read %s: %v", addr, err)
	}
	if got := strings.TrimSpace(line); got != want {
		fail("%s sent %q, want %q (wrong RegisterFunc bean selected)", addr, got, want)
	}
	fmt.Printf("%s -> %s\n", addr, want)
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
