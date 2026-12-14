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

// Command middleware is the goframe/http middleware example. The starter
// installs nothing: the RegisterFunc owns the chain. It shows request-id and
// CORS middleware that add response headers, and goframe's native recovery
// turning a route panic into a 500 without taking the server down.
package main

import (
	"fmt"
	"io"
	"net"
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
	// The single RegisterFunc mounts the example's own middleware chain and
	// routes. ghttp recovers a panic at the route level itself, so the example
	// does not install a redundant recovery middleware; it only proves the
	// native recovery keeps the server alive.
	gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
		return func(_ string, s *StarterGoFrameHTTP.Server) error {
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.Middleware(requestID, cors)
				group.GET("/hello", func(r *ghttp.Request) {
					r.Response.Write("Hello, middleware!")
				})
				group.GET("/panic", func(r *ghttp.Request) {
					panic("boom")
				})
			})
			return nil
		}
	}).Caller(1)
}

// requestID adds a stable request identifier. A real application would
// generate one per request.
func requestID(r *ghttp.Request) {
	r.Response.Header().Set("X-Request-Id", "req-1")
	r.Middleware.Next()
}

// cors adds a permissive CORS header.
func cors(r *ghttp.Request) {
	r.Response.Header().Set("Access-Control-Allow-Origin", "*")
	r.Middleware.Next()
}

const (
	addr = "127.0.0.1:18082"
	base = "http://" + addr
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i http://127.0.0.1:18082/hello && curl -i http://127.0.0.1:18082/panic")

	assertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest asserts the headers the chain adds, that a panic becomes a 500, and
// that the server still serves after it.
func runTest() {
	status, header, body := get(base + "/hello")
	assertStatus(status, http.StatusOK)
	assertBody(body, "Hello, middleware!")
	assertHeader(header, "X-Request-Id", "req-1")
	assertHeader(header, "Access-Control-Allow-Origin", "*")
	fmt.Println("middleware headers:", header.Get("X-Request-Id"), header.Get("Access-Control-Allow-Origin"))

	status, _, body = get(base + "/panic")
	assertStatus(status, http.StatusInternalServerError)
	if !strings.Contains(body, "exception recovered") {
		fail("panic body: got %q", body)
	}
	fmt.Println("native recovery answered:", status, strings.TrimSpace(body))

	// The panic did not take the server down.
	status, _, body = get(base + "/hello")
	assertStatus(status, http.StatusOK)
	assertBody(body, "Hello, middleware!")
	fmt.Println("server still serving after the panic")
}

func get(url string) (int, http.Header, string) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		fail("read %s: %v", url, err)
	}
	return resp.StatusCode, resp.Header, string(body)
}

func assertStatus(got, want int) {
	if got != want {
		fail("unexpected status: got %d want %d", got, want)
	}
}

func assertHeader(h http.Header, key, want string) {
	if got := h.Get(key); got != want {
		fail("header %s: got %q want %q", key, got, want)
	}
}

func assertBody(got, want string) {
	if strings.TrimSpace(got) != want {
		fail("unexpected body: got %q want %q", got, want)
	}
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

// init sets the working directory to the directory where this source file
// resides, so conf/app.properties resolves however the binary is launched.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
