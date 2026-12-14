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

// Command example mounts the application's own middleware chain on one hertz
// server. The starter ships no middleware — it builds the engine with
// server.New, which installs none — so the RegisterFunc adds them: recovery,
// request ID and the access log on the engine, CORS on the /api group only.
// The app self-asserts each middleware and exits non-zero on failure.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(_ string, s *StarterHertz.Server) error {
			h := s.Hertz()

			// Engine-level middleware runs for every route, in this order.
			// The access log is outermost ON PURPOSE. A panic unwinds the call
			// stack, skipping every middleware's code after its Next() call,
			// so a logger placed inside recovery never writes its line for a
			// request that panicked. With recovery inside the logger, the
			// panic is turned into a 500 response and the chain returns
			// normally, and the log records that 500.
			h.Use(accessLog(os.Stdout), recovery())

			// Group-level middleware runs only for the group's routes: the
			// CORS policy is scoped to /api, so a route mounted elsewhere
			// would carry no CORS headers at all.
			api := h.Group("/api", requestID(), cors())
			api.GET("/greet", func(_ context.Context, c *app.RequestContext) {
				c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.Query("name")})
			})
			api.GET("/panic", func(_ context.Context, c *app.RequestContext) {
				panic("a handler failed")
			})
			// cors() answers the preflight itself; the route only exists so
			// the OPTIONS request reaches the group's middleware chain.
			api.OPTIONS("/*path", func(_ context.Context, c *app.RequestContext) {
				c.Status(http.StatusNoContent)
			})
			return nil
		}
	}).Caller(1)
}

// recovery turns a panic in a later handler into a 500 JSON response with a
// body the client can rely on. It is the hertz idiom: a middleware is a
// handler that calls Next to run the rest of the chain, and a recovered panic
// writes the response and aborts the chain. Place it inside the access log
// (see the RegisterFunc) — the reverse order logs nothing for a request that
// panicked.
//
// The engine has a last line of defence of its own: it recovers whatever
// escapes the chain and hands it to its PanicHandler, which by default logs
// the stack and answers a bare 500. A process is never taken down by a
// panicking handler; what the middleware adds is the JSON contract, the
// abort that stops later handlers, and a log line that carries the request.
func recovery() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		defer func() {
			if err := recover(); err != nil {
				fmt.Fprintf(os.Stderr, "recovered: %v\n", err)
				c.Abort()
				c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal server error"})
			}
		}()
		c.Next(ctx)
	}
}

// requestID gives every request a correlation ID. An X-Request-ID the caller
// sent is kept, so it survives across services; otherwise one is generated.
// The response carries it back either way.
func requestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := string(c.GetHeader("X-Request-ID"))
		if id == "" {
			id = newID()
		}
		// Also set on the request, so handlers further down read one value.
		c.Request.Header.Set("X-Request-ID", id)
		c.Header("X-Request-ID", id)
		c.Next(ctx)
	}
}

// accessLog writes one line per request once the chain has finished: method,
// path, status and how long the whole chain took.
func accessLog(w io.Writer) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Next(ctx)
		fmt.Fprintf(w, "access method=%s path=%s status=%d duration=%s\n",
			string(c.Request.Method()), string(c.Request.Path()), c.Response.StatusCode(), time.Since(start).Round(time.Microsecond))
	}
}

// cors is the CORS policy of the /api group. It sets the headers on every
// response and answers a preflight itself with 204, aborting the chain: there
// is no handler behind an OPTIONS request.
func cors() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "X-Request-ID")
		if string(c.Request.Method()) == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next(ctx)
	}
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate request id: %v", err))
	}
	return hex.EncodeToString(b[:])
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i http://127.0.0.1:8051/api/greet ; curl -i http://127.0.0.1:8051/api/panic ; curl -i -X OPTIONS http://127.0.0.1:8051/api/greet")
}

const appBase = "http://127.0.0.1:8051"

// runTest asserts each middleware from the outside: the request ID the caller
// sent comes back, a missing one is generated, a panicking handler answers
// 500 and leaves the server alive, the CORS headers are on /api responses,
// and the preflight is answered. fail exits non-zero.
func runTest() {
	// requestID keeps the caller's ID and echoes it back; CORS headers ride
	// along because the route is under /api.
	req, _ := http.NewRequest(http.MethodGet, appBase+"/api/greet?name=world", nil)
	req.Header.Set("X-Request-ID", "req-123")
	resp, body := do(req)
	assertBody(body, `{"message":"Hi, world"}`)
	assertEqual(resp.Header.Get("X-Request-ID"), "req-123", "X-Request-ID on /api/greet")
	assertEqual(resp.Header.Get("Access-Control-Allow-Origin"), "*", "Access-Control-Allow-Origin on /api/greet")

	// requestID generates an ID when the caller sends none.
	resp, _ = do(nil)
	if resp.Header.Get("X-Request-ID") == "" {
		fail("no X-Request-ID generated for a request without one")
	}

	// recovery: the handler panics, the caller gets a 500 JSON body...
	req, _ = http.NewRequest(http.MethodGet, appBase+"/api/panic", nil)
	req.Header.Set("X-Request-ID", "req-panic")
	resp, body = do(req)
	if resp.StatusCode != http.StatusInternalServerError {
		fail("/api/panic: got status %d, want 500", resp.StatusCode)
	}
	assertBody(body, `{"error":"internal server error"}`)
	// ...and the request ID still comes back, so the failure is correlatable.
	assertEqual(resp.Header.Get("X-Request-ID"), "req-panic", "X-Request-ID on /api/panic")

	// ...and the process is still serving afterwards.
	resp, _ = do(nil)
	if resp.StatusCode != http.StatusOK {
		fail("server did not survive the recovered panic: got status %d", resp.StatusCode)
	}

	// cors: the preflight is answered with 204 and names what is allowed.
	req, _ = http.NewRequest(http.MethodOptions, appBase+"/api/greet", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "X-Request-ID")
	resp, _ = do(req)
	if resp.StatusCode != http.StatusNoContent {
		fail("preflight: got status %d, want 204", resp.StatusCode)
	}
	assertEqual(resp.Header.Get("Access-Control-Allow-Origin"), "*", "Access-Control-Allow-Origin on preflight")
	if m := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(m, "GET") {
		fail("preflight: Access-Control-Allow-Methods %q does not allow GET", m)
	}
	if h := resp.Header.Get("Access-Control-Allow-Headers"); !strings.Contains(h, "X-Request-ID") {
		fail("preflight: Access-Control-Allow-Headers %q does not allow X-Request-ID", h)
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// do performs the request and returns the response and its body; the caller
// checks the status. req may be nil, which means a plain GET of /api/greet.
func do(req *http.Request) (*http.Response, []byte) {
	if req == nil {
		req, _ = http.NewRequest(http.MethodGet, appBase+"/api/greet?name=world", nil)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("request %s: %v", req.URL, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, body
}

func assertBody(got []byte, want string) {
	if strings.TrimSpace(string(got)) != want {
		fail("unexpected body: got %s want %s", got, want)
	}
}

func assertEqual(got, want, what string) {
	if got != want {
		fail("%s: got %q want %q", what, got, want)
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
