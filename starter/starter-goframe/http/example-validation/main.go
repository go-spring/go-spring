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

// Command example-validation shows request validation in a goframe typed
// handler. The request struct carries `v` tags; ghttp parses and validates it
// before calling the handler, so an invalid request never reaches the
// business code. The starter shapes nothing: the example's own middleware
// turns the framework error into a 400 JSON response.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gogf/gf/v2/errors/gcode"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// The only Driver bean, so the entry may select it by name.
	gs.Provide(func() StarterGoFrameHTTP.Driver { return validationDriver{} }).Name("validationDriver")
}

// handlerCalls counts handler invocations so the self-test can prove that a
// request failing validation never gets past the framework's parse step.
var handlerCalls atomic.Int64

// validationDriver is the standard assembly plus the example's own routes and
// response middleware.
type validationDriver struct{}

func (validationDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr := g.Server(c.Name)
	svr.SetAddr(c.Addr)
	svr.Group("/", func(group *ghttp.RouterGroup) {
		// The starter does not wrap responses. This middleware maps goframe's
		// validation error to HTTP 400; using ghttp.MiddlewareHandlerResponse
		// instead would return the same code inside a 200 envelope.
		group.Middleware(respond)
		group.GET("/health", func(r *ghttp.Request) {
			r.Response.Write("ok")
		})
		group.POST("/greet", greet)
	})
	return StarterGoFrameHTTP.NewServer(svr), nil
}

// greetReq is the typed handler's request. ghttp validates it against the `v`
// tags before calling greet. Age is kept as a string so the `integer` rule
// rejects non-numeric input; the conversion to a number happens afterwards.
type greetReq struct {
	Name string `json:"name" v:"required|length:2,16"`
	Age  string `json:"age"  v:"required|integer|between:1,150"`
}

type greetRes struct {
	Message string `json:"message"`
}

// envelope is the example's response shape. The starter does not define one.
type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// greet runs only for a request that passed validation.
func greet(ctx context.Context, req *greetReq) (*greetRes, error) {
	handlerCalls.Add(1)
	return &greetRes{Message: fmt.Sprintf("Hello, %s (age %s)!", req.Name, req.Age)}, nil
}

// respond writes the envelope for both paths: a handler result is code 0, and
// a parse/validation error is a 400 carrying the framework code and message.
func respond(r *ghttp.Request) {
	r.Middleware.Next()
	if r.Response.BufferLength() > 0 || r.Response.BytesWritten() > 0 {
		return
	}

	err := r.GetError()
	if err == nil {
		r.Response.WriteJson(envelope{
			Code:    gcode.CodeOK.Code(),
			Message: gcode.CodeOK.Message(),
			Data:    r.GetHandlerResponse(),
		})
		return
	}

	status := http.StatusInternalServerError
	code := gerror.Code(err)
	switch code {
	case gcode.CodeValidationFailed, gcode.CodeInvalidRequest, gcode.CodeInvalidParameter:
		status = http.StatusBadRequest
	}
	body, _ := json.Marshal(envelope{Code: code.Code(), Message: err.Error()})
	r.Response.WriteStatus(status, body)
}

const (
	addr = "127.0.0.1:8020"
	url  = "http://" + addr + "/greet"
)

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "curl -s -X POST http://127.0.0.1:8020/greet -H 'Content-Type: application/json' -d '{\"name\":\"Go-Spring\",\"age\":\"10\"}'")

	assertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
}

// runTest covers the three shapes: a valid request reaches the handler, a
// missing required field and a non-integer value are both rejected with 400
// before it, and the handler-call counter proves the rejection happened first.
func runTest() {
	waitForServer()

	status, body := postJSON(`{"name":"Go-Spring","age":"10"}`)
	assertStatus(status, http.StatusOK)
	env := decode(body)
	if env.Code != gcode.CodeOK.Code() {
		fail("valid request: got code %d body %s", env.Code, body)
	}
	data, _ := env.Data.(map[string]any)
	if got, _ := data["message"].(string); got != "Hello, Go-Spring (age 10)!" {
		fail("valid request: got data %v", env.Data)
	}
	if got := handlerCalls.Load(); got != 1 {
		fail("valid request: handler calls = %d, want 1", got)
	}
	fmt.Println("valid request:", data["message"])

	// Missing required field: ghttp sets the validation error before calling
	// the handler; the example middleware answers 400.
	status, body = postJSON(`{"age":"10"}`)
	assertStatus(status, http.StatusBadRequest)
	env = decode(body)
	assertValidationError(env, body, "Name")
	if got := handlerCalls.Load(); got != 1 {
		fail("missing name reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("missing required field rejected:", status, env.Message)

	// Non-integer value: the `integer` rule fails during the same parse step.
	status, body = postJSON(`{"name":"Go-Spring","age":"abc"}`)
	assertStatus(status, http.StatusBadRequest)
	env = decode(body)
	assertValidationError(env, body, "Age")
	if got := handlerCalls.Load(); got != 1 {
		fail("bad type reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("non-integer value rejected:", status, env.Message)

	// The upper bound is inclusive and still reaches the handler.
	status, body = postJSON(`{"name":"Boundary","age":"150"}`)
	assertStatus(status, http.StatusOK)
	env = decode(body)
	if env.Code != gcode.CodeOK.Code() {
		fail("boundary request: got code %d body %s", env.Code, body)
	}
	if got := handlerCalls.Load(); got != 2 {
		fail("boundary request: handler calls = %d, want 2", got)
	}
	fmt.Println("boundary request accepted:", body)
}

// waitForServer polls /health, which does not count as a handler call, until
// the listener is up; the self-test starts alongside the container.
func waitForServer() {
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		resp, err := client.Get("http://" + addr + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			fail("server did not become ready: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func postJSON(body string) (int, string) {
	status, resp, err := post(body)
	if err != nil {
		fail("POST %s: %v", url, err)
	}
	return status, resp
}

func post(body string) (int, string, error) {
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(data), nil
}

func decode(body string) envelope {
	var env envelope
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		fail("decode response %q: %v", body, err)
	}
	// Unmarshal leaves Data as map[string]any; the assertions below use that.
	return env
}

func assertValidationError(env envelope, body, field string) {
	if env.Code != gcode.CodeValidationFailed.Code() {
		fail("got code %d body %s, want %d", env.Code, body, gcode.CodeValidationFailed.Code())
	}
	if !strings.Contains(strings.ToLower(env.Message), strings.ToLower(field)) {
		fail("message %q does not name %s", env.Message, field)
	}
}

func assertStatus(got, want int) {
	if got != want {
		fail("unexpected status: got %d want %d", got, want)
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
// resides, so the relative conf directory resolves however the binary is
// launched.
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
