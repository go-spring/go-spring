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

// Command example is starter-echo's middleware example: one instance whose
// Server bean mounts a middleware chain the application wrote itself —
// recovery, request ID, access log and CORS. The starter ships none of them,
// recovery included. The app self-asserts each behavior and exits non-zero on
// failure.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterEcho "go-spring.org/starter-echo"
)

// requestIDHeader is both the request header a caller may supply and the
// response header the server always sets.
const requestIDHeader = "X-Request-ID"

// accessCount counts the lines the access-log middleware wrote, so the smoke
// test can prove the middleware ran without scraping its own stdout.
var accessCount atomic.Int64

func init() {
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}

	// Recovery: echo does not recover a panicking handler — net/http
	// recovers it per connection and closes it — so the application
	// supplies the recovering middleware. It turns the panic into an
	// error and hands it straight to HTTPErrorHandler, which owns the
	// shape of the answer: every plain error becomes one JSON body, and
	// an echo.HTTPError keeps the status its handler chose. Answering
	// here rather than returning the error keeps the answer inside the
	// middleware chain, so the access log sees the real status.
	s.Echo.HTTPErrorHandler = jsonErrorHandler

	// Middleware run in the order they are added: the request ID is
	// assigned first so the access log can name the request, and the
	// access log wraps recovery so a request that ends in a panic is
	// still logged, with its final status.
	s.Echo.Use(requestID, accessLog, recovery)

	api := s.Echo.Group("/api", cors())
	api.OPTIONS("/greet", noContent)
	api.OPTIONS("/panic", noContent)
	api.GET("/greet", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{
			"message":    "Hi, " + c.QueryParam("name"),
			"request_id": c.Request().Header.Get(requestIDHeader),
		})
	})
	api.GET("/panic", func(c echo.Context) error {
		panic("a handler that gives up")
	})
	return s, nil
}

// jsonErrorHandler is the application's recovery surface: a panic recovered by
// echo, or any plain error a handler returns, becomes a 500 JSON body; an
// echo.HTTPError keeps the status its handler chose.
func jsonErrorHandler(err error, c echo.Context) {
	code := http.StatusInternalServerError
	var he *echo.HTTPError
	if errors.As(err, &he) {
		code = he.Code
	}
	if !c.Response().Committed {
		_ = c.JSON(code, map[string]any{"error": http.StatusText(code)})
	}
}

// recovery turns a panic in a later middleware or in the handler into an
// error and answers it through HTTPErrorHandler, like any other failure,
// instead of the connection being dropped.
func recovery(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) (err error) {
		defer func() {
			if r := recover(); r != nil {
				c.Echo().HTTPErrorHandler(fmt.Errorf("%v", r), c)
				err = nil
			}
		}()
		return next(c)
	}
}

// requestID assigns the request an ID when the caller sent none, echoes a
// supplied one, and always sets it on the response.
func requestID(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		id := c.Request().Header.Get(requestIDHeader)
		if id == "" {
			id = newRequestID()
			c.Request().Header.Set(requestIDHeader, id)
		}
		c.Response().Header().Set(requestIDHeader, id)
		return next(c)
	}
}

// accessLog writes one line per request with the method, path, final status
// and duration. It wraps the writer because a handler may never call
// WriteHeader; the zero status then means 200, as net/http does.
func accessLog(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		start := time.Now()
		w := &statusWriter{ResponseWriter: c.Response().Writer, status: http.StatusOK}
		c.Response().Writer = w
		err := next(c)
		accessCount.Add(1)
		fmt.Printf("access method=%s path=%s status=%d duration=%s\n",
			c.Request().Method, c.Request().URL.Path, w.status, time.Since(start).Round(time.Millisecond))
		return err
	}
}

// cors answers a CORS preflight on the /api group and marks every response of
// the group with the same policy.
func cors() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Response().Header()
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Access-Control-Allow-Methods", http.MethodGet+", "+http.MethodOptions)
			h.Set("Access-Control-Allow-Headers", requestIDHeader)
			if c.Request().Method == http.MethodOptions {
				return c.NoContent(http.StatusNoContent)
			}
			return next(c)
		}
	}
}

func noContent(c echo.Context) error { return c.NoContent(http.StatusNoContent) }

// statusWriter records the status the handler wrote.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// newRequestID returns a random 128-bit ID in hex, the way a production
// request ID would be minted.
func newRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("generate request id: %v", err))
	}
	return hex.EncodeToString(b)
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i http://127.0.0.1:8022/api/greet?name=world")
}

const appBase = "http://127.0.0.1:8022"

// runTest asserts the four behaviors of the chain; a wrong answer exits
// non-zero.
func runTest() {
	// Request ID: a request without one gets a generated ID on the response.
	resp := get("/api/greet?name=world", "").AssertStatus(http.StatusOK)
	resp.AssertBody(fmt.Sprintf(`{"message":"Hi, world","request_id":"%s"}`, resp.Header.Get(requestIDHeader)))
	if len(resp.Header.Get(requestIDHeader)) != 32 {
		smoke.Fail("generated request id %q is not 128-bit hex", resp.Header.Get(requestIDHeader))
	}

	// Request ID: a supplied ID is echoed back, in the header and in the body.
	get("/api/greet", "req-7").
		AssertStatus(http.StatusOK).
		AssertHeader(requestIDHeader, "req-7").
		AssertBody(`{"message":"Hi, ","request_id":"req-7"}`)

	// Recovery: a panicking handler answers 500 JSON and the process survives.
	get("/api/panic", "").AssertStatus(http.StatusInternalServerError).
		AssertBody(`{"error":"Internal Server Error"}`)
	get("/api/greet?name=again", "").AssertStatus(http.StatusOK)

	// CORS: the preflight is answered by the policy, not by the route.
	req, _ := http.NewRequest(http.MethodOptions, appBase+"/api/greet", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", requestIDHeader)
	pre := smoke.Do(req).AssertStatus(http.StatusNoContent).
		AssertHeader("Access-Control-Allow-Origin", "*")
	if !strings.Contains(pre.Header.Get("Access-Control-Allow-Headers"), requestIDHeader) {
		smoke.Fail("preflight: Access-Control-Allow-Headers is %q, want it to allow %s",
			pre.Header.Get("Access-Control-Allow-Headers"), requestIDHeader)
	}

	// Access log: one line per request, so the counter is at least the number
	// of requests made so far.
	if n := accessCount.Load(); n < 4 {
		smoke.Fail("access log: %d lines for at least 4 requests", n)
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// get fetches appBase+path, sending id as the request ID header unless it is
// empty.
func get(path, id string) smoke.Resp {
	req, _ := http.NewRequest(http.MethodGet, appBase+path, nil)
	if id != "" {
		req.Header.Set(requestIDHeader, id)
	}
	return smoke.Do(req)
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
