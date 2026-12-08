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

// Command example is starter-goframe/http's example: the application exports
// the server itself and binds its routes through the ServiceRegister it passes
// to StarterGoFrameHTTP.NewServer. The component ships no middleware, so the
// routes below are the application's own. The app self-asserts the routes and
// exits non-zero on failure.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// The component registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.http.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.http.server.addr"))
}

// NewServer builds the server from ${spring.goframe.http.server} and binds
// the example's routes.
func NewServer(cfg StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	return StarterGoFrameHTTP.NewServer(cfg, register)
}

// register owns the routes: goframe's response-wrapping middleware already
// sits on the group, so handlers write to the response buffer directly.
func register(group *ghttp.RouterGroup) {
	group.ALL("/hello", func(r *ghttp.Request) {
		r.Response.Writeln("Hello World!")
	})
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8000/hello")
}

const appBase = "http://127.0.0.1:8000"

// runTest walks the example's routes; fail exits non-zero.
func runTest() {
	_, body := get(appBase + "/hello")
	assertBody(body, "Hello World!")
}

// get performs the request and fails unless the response is 200.
func get(url string) (*http.Response, []byte) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail("unexpected status for %s: got %d", url, resp.StatusCode)
	}
	return resp, body
}

func assertBody(got []byte, want string) {
	if strings.TrimSpace(string(got)) != want {
		fail("unexpected body: got %s want %s", got, want)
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
