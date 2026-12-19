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

// Command validation shows request validation in a goframe typed
// handler. The request struct carries `v` tags; ghttp parses and validates it
// before calling the handler, so an invalid request never reaches the
// business code. The starter shapes nothing: the example's own middleware
// turns the framework error into a 400 JSON response.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gogf/gf/v2/errors/gcode"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.goframe-http.api).
	gs.Provide(func() StarterGoFrameHTTP.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config,
	runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	s, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		// The starter does not wrap responses. This middleware maps
		// goframe's validation error to HTTP 400; using
		// ghttp.MiddlewareHandlerResponse instead would return the same
		// code inside a 200 envelope.
		group.Middleware(respond)
		group.GET("/health", func(r *ghttp.Request) {
			r.Response.Write("ok")
		})
		group.POST("/greet", greet)
	})
	return s, nil
}

// handlerCalls counts handler invocations so the self-test can prove that a
// request failing validation never gets past the framework's parse step.
var handlerCalls atomic.Int64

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
	addr = "127.0.0.1:18083"
	url  = "http://" + addr + "/greet"
)

func main() {
	smoke.Main(func() {
		runTest()
	}, "curl -s -X POST http://127.0.0.1:18083/greet -H 'Content-Type: application/json' -d '{\"name\":\"Go-Spring\",\"age\":\"10\"}'")

	smoke.AssertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest covers the three shapes: a valid request reaches the handler, a
// request the rules reject never does, and the bound is inclusive; a wrong
// answer exits non-zero.
func runTest() {
	smoke.WaitReady("http://"+addr+"/health", 8*time.Second)

	// A valid request reaches the handler once and answers the envelope.
	resp := post(`{"name":"Go-Spring","age":"10"}`).AssertStatus(http.StatusOK)
	var env envelope
	resp.JSON(&env)
	if env.Code != gcode.CodeOK.Code() {
		smoke.Fail("valid request: got code %d body %s", env.Code, resp.Body)
	}
	data, _ := env.Data.(map[string]any)
	if got, _ := data["message"].(string); got != "Hello, Go-Spring (age 10)!" {
		smoke.Fail("valid request: got data %v", env.Data)
	}
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("valid request: handler calls = %d, want 1", got)
	}
	fmt.Println("valid request:", data["message"])

	// Missing required field: ghttp sets the validation error before calling
	// the handler; the example middleware answers 400.
	invalid := post(`{"age":"10"}`).AssertStatus(http.StatusBadRequest)
	assertValidationError(invalid, "Name")
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("missing name reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("missing required field rejected:", invalid.Body)

	// Non-integer value: the `integer` rule fails during the same parse step.
	invalid = post(`{"name":"Go-Spring","age":"abc"}`).AssertStatus(http.StatusBadRequest)
	assertValidationError(invalid, "Age")
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("bad type reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("non-integer value rejected:", invalid.Body)

	// The upper bound is inclusive and still reaches the handler.
	resp = post(`{"name":"Boundary","age":"150"}`).AssertStatus(http.StatusOK)
	env = envelope{}
	resp.JSON(&env)
	if env.Code != gcode.CodeOK.Code() {
		smoke.Fail("boundary request: got code %d body %s", env.Code, resp.Body)
	}
	if got := handlerCalls.Load(); got != 2 {
		smoke.Fail("boundary request: handler calls = %d, want 2", got)
	}
	fmt.Println("boundary request accepted:", resp.Body)
}

// post sends body to /greet as JSON.
func post(body string) smoke.Resp {
	return smoke.Post(url, "application/json", body)
}

// assertValidationError checks that the 400 body is goframe's validation
// envelope and that its message names field.
func assertValidationError(resp smoke.Resp, field string) {
	var env envelope
	resp.JSON(&env)
	if env.Code != gcode.CodeValidationFailed.Code() {
		smoke.Fail("got code %d body %s, want %d", env.Code, resp.Body, gcode.CodeValidationFailed.Code())
	}
	if !strings.Contains(strings.ToLower(env.Message), strings.ToLower(field)) {
		smoke.Fail("message %q does not name %s", env.Message, field)
	}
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
