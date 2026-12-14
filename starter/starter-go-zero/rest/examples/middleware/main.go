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

// Command examples/middleware shows the middleware split:
//
//   - go-zero's built-in middlewares (recovery, log, timeout, stats and the
//     rest) are switched by the native RestConf in conf/api.yaml, so they are
//     configuration, not code.
//   - the application's own middleware is installed on the live server with
//     s.Use inside the RegisterFunc.
//
// A panic in the handler is recovered by go-zero's built-in recovery; the
// process stays up and the next call succeeds. The app self-asserts this and
// exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

const addr = "127.0.0.1:8888"

// calls counts invocations of the application's middleware. The self-test uses
// it to prove the middleware is really in the chain, not just present in the
// route table.
var calls atomic.Int64

func init() {
	gs.Provide(func() StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			// Use appends to go-zero's own chain. The built-in recovery wraps
			// the application's middleware, so a panic below is recovered
			// natively.
			s.Use(counting)
			s.Use(requestID)

			s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
			s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/panic", Handler: boom})
			return nil
		}
	}).Caller(1)
}

// counting is the application's middleware: it counts and passes through.
func counting(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		next(w, r)
	}
}

// requestID stamps a request id on the response, from the request when the
// caller supplied one.
func requestID(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("x-request-id")
		if id == "" {
			id = "generated"
		}
		w.Header().Set("x-request-id", id)
		next(w, r)
	}
}

func greet(w http.ResponseWriter, r *http.Request) {
	httpx.OkJson(w, map[string]string{"message": "Hi, " + r.URL.Query().Get("name")})
}

// boom panics on purpose. go-zero's built-in RecoverHandler turns it into a 500
// instead of killing the process.
func boom(http.ResponseWriter, *http.Request) {
	panic("boom")
}

func main() {
	gs.RunSmoke(func() {
		waitForServer()
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl -i http://127.0.0.1:8888/greet?name=world")
}

func runTest() {
	// The application's middleware ran and its header reached the client.
	resp := do("GET", "/greet?name=world")
	if resp.status != http.StatusOK {
		fail("greet: got status %d want 200 (%s)", resp.status, resp.body)
	}
	if got := resp.header.Get("x-request-id"); got != "generated" {
		fail("greet: x-request-id = %q, want generated", got)
	}
	fmt.Println("application middleware ran:", resp.body)

	// A panic in the handler is recovered by go-zero's built-in recovery.
	resp = do("GET", "/panic")
	if resp.status != http.StatusInternalServerError {
		fail("panic: got status %d want 500 (%s)", resp.status, resp.body)
	}
	fmt.Println("panic recovered by the native recovery middleware")

	// The process is still serving: recovery did not take the server down.
	resp = do("GET", "/greet?name=after")
	if resp.status != http.StatusOK {
		fail("after panic: got status %d want 200 (%s)", resp.status, resp.body)
	}
	if got := calls.Load(); got < 3 {
		fail("application middleware calls = %d, want at least 3", got)
	}
	fmt.Println("server still serving after the panic; middleware calls:", calls.Load())
}

type response struct {
	status int
	header http.Header
	body   string
}

func do(method, path string) response {
	req, err := http.NewRequestWithContext(context.Background(), method, "http://"+addr+path, nil)
	if err != nil {
		fail("build request %s %s: %v", method, path, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("request %s %s: %v", method, path, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return response{status: resp.StatusCode, header: resp.Header, body: string(body)}
}

// waitForServer polls /greet until the listener is up.
func waitForServer() {
	deadline := time.Now().Add(8 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/greet")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			fail("server did not become ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to this source file's directory, so relative
// config loading works from any cwd.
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
