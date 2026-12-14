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

// Command example is starter-echo's validation example: one instance whose
// handlers bind the request through echo's binder and validate it through a
// validator the application installs on the engine. Neither is the starter's:
// binding and validation live in the RegisterFunc, with the routes. The app
// self-asserts each behavior and exits non-zero on failure.
package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

// orderReq is the body of POST /orders. The validate tags are the contract;
// the json tags are what echo's binder reads.
type orderReq struct {
	Item  string `json:"item" validate:"required,min=1,max=32"`
	Count int    `json:"count" validate:"required,gt=0,lte=100"`
}

// fieldError names one failed field by its wire name and the tag it broke.
type fieldError struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
}

// greetReq is bound from the query string of GET /greet: echo's binder binds
// query parameters only for explicit query tags.
type greetReq struct {
	Name string `query:"name" validate:"required"`
}

func init() {
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(name string, s *StarterEcho.Server) error {
			e := s.Echo()

			// Echo ships no validator: c.Validate answers
			// ErrValidatorNotRegistered until the application installs one on
			// the engine. go-playground/validator is the usual choice, and it
			// is the application's dependency, not the starter's.
			e.Validator = &goPlaygroundValidator{v: validator.New()}

			// A failed bind or validation is returned as an echo.HTTPError so
			// the one error handler below owns the shape of every 400.
			e.HTTPErrorHandler = jsonErrorHandler

			e.POST("/orders", createOrder)
			e.GET("/greet", greet)
			return nil
		}
	}).Caller(1)
}

// goPlaygroundValidator adapts go-playground/validator to echo's Validator.
type goPlaygroundValidator struct {
	v *validator.Validate
}

func (cv *goPlaygroundValidator) Validate(i any) error { return cv.v.Struct(i) }

func createOrder(c echo.Context) error {
	var req orderReq
	if err := bindAndValidate(c, &req); err != nil {
		return err
	}
	// Deterministic, so the smoke test can assert the whole body.
	return c.JSON(http.StatusOK, map[string]any{
		"order_id": "ord-" + req.Item,
		"item":     req.Item,
		"count":    req.Count,
	})
}

func greet(c echo.Context) error {
	var req greetReq
	if err := bindAndValidate(c, &req); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + req.Name})
}

// bindAndValidate runs the framework's two steps in order. A body that cannot
// be bound is a malformed request; a bound request that fails the tags is a
// validation failure, and the answer names the fields. Branching on
// validator.ValidationErrors is what keeps the two apart: any other error from
// Validate is not a validation verdict and is returned unchanged.
func bindAndValidate(c echo.Context, i any) error {
	if err := c.Bind(i); err != nil {
		var he *echo.HTTPError
		if errors.As(err, &he) {
			return echo.NewHTTPError(http.StatusBadRequest, map[string]string{"error": "malformed request"})
		}
		return err
	}
	if err := c.Validate(i); err != nil {
		var ves validator.ValidationErrors
		if !errors.As(err, &ves) {
			return err
		}
		fields := make([]fieldError, 0, len(ves))
		names := wireNames(i)
		for _, fe := range ves {
			// The validator reports Go field names; the caller sent the wire
			// names from the tags, so the answer translates back.
			fields = append(fields, fieldError{Field: names[fe.Field()], Rule: fe.Tag()})
		}
		return echo.NewHTTPError(http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
	}
	return nil
}

// wireNames maps each struct field's Go name to the name it carries on the
// wire: its json tag, else its query tag, else the Go name.
func wireNames(i any) map[string]string {
	names := make(map[string]string)
	t := reflect.TypeOf(i)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return names
	}
	for _, f := range reflect.VisibleFields(t) {
		name := f.Name
		for _, tag := range []string{"json", "query"} {
			if v, ok := f.Tag.Lookup(tag); ok && v != "-" {
				name = strings.Split(v, ",")[0]
				break
			}
		}
		names[f.Name] = name
	}
	return names
}

// jsonErrorHandler answers every echo.HTTPError with its own status and its
// message as the JSON body, and any other error as a plain 500.
func jsonErrorHandler(err error, c echo.Context) {
	code := http.StatusInternalServerError
	var he *echo.HTTPError
	if errors.As(err, &he) {
		if he.Internal != nil {
			if herr, ok := he.Internal.(*echo.HTTPError); ok {
				he = herr
			}
		}
		code = he.Code
		if he.Message == nil || he.Message == http.StatusText(code) {
			_ = c.JSON(code, map[string]string{"error": http.StatusText(code)})
			return
		}
		_ = c.JSON(code, he.Message)
		return
	}
	_ = c.JSON(code, map[string]string{"error": http.StatusText(code)})
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i -X POST -d '{\"item\":\"book\",\"count\":2}' http://127.0.0.1:8041/orders")
}

const appBase = "http://127.0.0.1:8041"

// runTest asserts the five behaviors; fail exits non-zero.
func runTest() {
	// A valid order binds, validates and is answered with its order id.
	resp, body := do(http.MethodPost, appBase+"/orders", `{"item":"book","count":2}`)
	assertStatus(resp, http.StatusOK)
	assertBody(body, `{"count":2,"item":"book","order_id":"ord-book"}`)

	// A missing field fails validation and the answer names it.
	resp, body = do(http.MethodPost, appBase+"/orders", `{"count":2}`)
	assertStatus(resp, http.StatusBadRequest)
	assertBody(body, `{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}`)

	// A field outside its range fails validation too, by its own tag.
	resp, body = do(http.MethodPost, appBase+"/orders", `{"item":"book","count":101}`)
	assertStatus(resp, http.StatusBadRequest)
	assertBody(body, `{"error":"validation failed","fields":[{"field":"count","rule":"lte"}]}`)

	// A body that is not JSON never reaches validation.
	resp, body = do(http.MethodPost, appBase+"/orders", `{item:"book"`)
	assertStatus(resp, http.StatusBadRequest)
	assertBody(body, `{"error":"malformed request"}`)

	// Query binding validates the same way: name is required.
	resp, body = do(http.MethodGet, appBase+"/greet?name=world", "")
	assertStatus(resp, http.StatusOK)
	assertBody(body, `{"message":"Hi, world"}`)
	resp, body = do(http.MethodGet, appBase+"/greet", "")
	assertStatus(resp, http.StatusBadRequest)
	assertBody(body, `{"error":"validation failed","fields":[{"field":"name","rule":"required"}]}`)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// do performs the request and fails on a transport error; it does not check
// the status, because most assertions here are about 400s. The client ignores
// proxy environment variables so the loopback address is dialed directly.
func do(method, url, body string) (*http.Response, []byte) {
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		fail("build request %s: %v", url, err)
	}
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	resp, err := client.Do(req)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, b
}

var client = &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}

func assertStatus(resp *http.Response, want int) {
	if resp.StatusCode != want {
		fail("status: got %d, want %d", resp.StatusCode, want)
	}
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
