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

// Command examples/validation shows request validation in a go-zero REST
// handler. httpx.Parse fills the request struct from the query/form, its
// Validate method enforces the business rules, and a request that fails
// either step is rendered by the application's error handler instead of
// reaching the business code. The app self-asserts the accepted and rejected
// requests and exits non-zero on failure.
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"context"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// The renderer is process-wide, as it is in go-zero. This example has one
	// route, so a request error is a 400 and anything else is a 500; a real
	// service would classify business errors the way examples/basic does.
	httpx.SetErrorHandler(func(err error) (int, any) {
		var re *requestError
		if errors.As(err, &re) {
			return http.StatusBadRequest, map[string]any{
				"code":    http.StatusBadRequest,
				"message": re.Error(),
			}
		}
		return http.StatusInternalServerError, map[string]any{
			"code":    http.StatusInternalServerError,
			"message": err.Error(),
		}
	})

	// The Server bean mounts the example's routes.
	gs.Provide(func() StarterGoZeroREST.Server { return apiServer{} }).Name("go-zero-rest")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(instance.REST)
	return instance, nil
}

// handlerCalls counts business-handler invocations. The self-test uses it to
// prove that a rejected request never got past Parse.
var handlerCalls atomic.Int64

// requestError marks an error as caused by the request rather than by the
// server. Both Parse failures and Validate failures are wrapped in it so the
// process-wide renderer can answer 400 without inspecting go-zero internals.
type requestError struct {
	err error
}

func (e *requestError) Error() string { return e.err.Error() }

func (e *requestError) Unwrap() error { return e.err }

// greetReq is parsed by httpx.Parse from the query string. A field without
// the optional tag is required, so a missing name or age fails during Parse.
type greetReq struct {
	Name string `form:"name"`
	Age  int    `form:"age"`
}

// Validate implements the validation.Validator interface that httpx.Parse
// looks for after parsing. It runs only when the fields were present and
// convertible, so it owns the semantic rules, not the type checks.
func (r greetReq) Validate() error {
	if r.Age < 0 || r.Age > 150 {
		return fmt.Errorf("age must be between 0 and 150, got %d", r.Age)
	}
	return nil
}

// routes owns the route table. /health is checked by the readiness loop and
// deliberately bypasses Parse, so it does not count as a business call.
func routes(server *rest.Server) {
	server.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/health",
		Handler: func(w http.ResponseWriter, _ *http.Request) {
			httpx.Ok(w)
		},
	})
	server.AddRoute(rest.Route{
		Method:  http.MethodGet,
		Path:    "/greet",
		Handler: greet,
	})
}

// greet runs only for a request that passed Parse and Validate.
func greet(w http.ResponseWriter, r *http.Request) {
	var req greetReq
	if err := httpx.Parse(r, &req); err != nil {
		httpx.ErrorCtx(r.Context(), w, &requestError{err: err})
		return
	}

	handlerCalls.Add(1)
	httpx.OkJson(w, map[string]string{
		"message": fmt.Sprintf("Hello, %s (age %d)!", req.Name, req.Age),
	})
}

const (
	addr = "127.0.0.1:8888"
	url  = "http://" + addr + "/greet"
)

func main() {
	smoke.Main(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl 'http://127.0.0.1:8888/greet?name=Go-Spring&age=10'")
	smoke.AssertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
}

// runTest covers both stages of validation: a missing required field and a
// non-integer value fail during Parse, an out-of-range value fails in
// Validate, and the handler-call counter proves none of them reached greet.
func runTest() {
	smoke.WaitReady(url, 8*time.Second)

	body := getJSON("?name=Go-Spring&age=10", http.StatusOK)
	if body["message"] != "Hello, Go-Spring (age 10)!" {
		smoke.Fail("valid request: got message %v", body["message"])
	}
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("valid request: handler calls = %d, want 1", got)
	}
	fmt.Println("valid request:", body["message"])

	// name is required by the form tag; Parse fails before Validate runs.
	body = getJSON("?age=10", http.StatusBadRequest)
	assertMessageContains(body, "name")
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("missing name reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("missing required field rejected:", body["message"])

	// age is an int field, so a non-numeric value fails during Parse.
	body = getJSON("?name=Go-Spring&age=abc", http.StatusBadRequest)
	assertMessageContains(body, "abc")
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("bad type reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("non-integer value rejected:", body["message"])

	// 151 passes Parse but fails Validate.
	body = getJSON("?name=Go-Spring&age=151", http.StatusBadRequest)
	assertMessageContains(body, "150")
	if got := handlerCalls.Load(); got != 1 {
		smoke.Fail("out-of-range age reached the handler: calls = %d, want 1", got)
	}
	fmt.Println("out-of-range value rejected:", body["message"])

	// Both bounds are inclusive and reach the handler.
	body = getJSON("?name=Boundary&age=0", http.StatusOK)
	if body["message"] != "Hello, Boundary (age 0)!" {
		smoke.Fail("lower boundary: got message %v", body["message"])
	}
	body = getJSON("?name=Boundary&age=150", http.StatusOK)
	if body["message"] != "Hello, Boundary (age 150)!" {
		smoke.Fail("upper boundary: got message %v", body["message"])
	}
	if got := handlerCalls.Load(); got != 3 {
		smoke.Fail("boundary requests: handler calls = %d, want 3", got)
	}
	fmt.Println("boundary requests accepted:", body["message"])
}

// getJSON performs one request and asserts both the status and the JSON
// object shape.
func getJSON(query string, wantStatus int) map[string]any {
	var v map[string]any
	smoke.Get(url + query).AssertStatus(wantStatus).JSON(&v)
	return v
}

// assertMessageContains checks that the rendered error names the cause.
func assertMessageContains(body map[string]any, want string) {
	message, _ := body["message"].(string)
	if !strings.Contains(strings.ToLower(message), strings.ToLower(want)) {
		smoke.Fail("error message %q does not contain %q", message, want)
	}
}

// init sets the working directory of the application to the directory where
// this source file resides, so conf/app.properties resolves the same however
// the binary is launched.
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
