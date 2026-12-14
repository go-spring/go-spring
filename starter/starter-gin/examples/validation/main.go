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

// Command example binds and validates requests with gin's own machinery. The
// starter validates nothing: binding (c.ShouldBindJSON, c.ShouldBindQuery) and
// the struct tags (form, binding) are the framework's, and they live in the
// RegisterFunc. A failed validation is answered as a 400 JSON body naming the
// offending field. The app self-asserts each case and exits non-zero on
// failure.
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

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

// orderRequest is the body of POST /orders. The binding tag is gin's, the
// rules after it are go-playground/validator's; gin runs both in
// ShouldBindJSON.
type orderRequest struct {
	Item  string `json:"item" binding:"required,min=1,max=32"`
	Count int    `json:"count" binding:"required,gt=0,lte=100"`
}

// greetRequest is the query of GET /greet.
type greetRequest struct {
	Name string `form:"name" binding:"required,min=1,max=32"`
}

// fieldError is one failing field in the 400 body.
type fieldError struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
}

func init() {
	gs.Provide(func() StarterGin.RegisterFunc {
		return func(_ string, s *StarterGin.Server) error {
			e := s.Engine()
			e.POST("/orders", func(c *gin.Context) {
				var req orderRequest
				// ShouldBindJSON decodes the body and then runs the binding
				// tags; one call covers malformed JSON and rule failures.
				if !bind(c, &req, c.ShouldBindJSON(&req)) {
					return
				}
				c.JSON(http.StatusOK, gin.H{"order_id": "ord-" + req.Item, "item": req.Item, "count": req.Count})
			})
			e.GET("/greet", func(c *gin.Context) {
				var req greetRequest
				if !bind(c, &req, c.ShouldBindQuery(&req)) {
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "Hi, " + req.Name})
			})
			return nil
		}
	}).Caller(1)
}

// bind turns a binding failure into a 400 response and reports false. A rule
// failure arrives as validator.ValidationErrors — the framework's error type,
// which is what the handler branches on to name the fields; anything else
// (malformed JSON, a wrong type) is a decode error with no field to name.
// req is the struct that was bound, used to report the field under the name
// the caller wrote (the json/form tag) rather than its Go name.
func bind(c *gin.Context, req any, err error) bool {
	if err == nil {
		return true
	}
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request", "detail": err.Error()})
		return false
	}
	fields := make([]fieldError, 0, len(verrs))
	for _, fe := range verrs {
		fields = append(fields, fieldError{Field: wireName(req, fe.Field()), Rule: fe.Tag()})
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": "validation failed", "fields": fields})
	return false
}

// wireName returns the key the caller used for the struct field name: the
// first name in its json or form tag, falling back to the Go name.
func wireName(req any, field string) string {
	t := reflect.TypeOf(req)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t != nil && t.Kind() == reflect.Struct {
		if f, ok := t.FieldByName(field); ok {
			for _, tag := range []string{"json", "form"} {
				if v, ok := f.Tag.Lookup(tag); ok {
					if name, _, _ := strings.Cut(v, ","); name != "" && name != "-" {
						return name
					}
				}
			}
		}
	}
	return field
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i -X POST -d '{\"item\":\"book\",\"count\":2}' http://127.0.0.1:8032/orders ; curl -i -X POST -d '{\"count\":2}' http://127.0.0.1:8032/orders")
}

const appBase = "http://127.0.0.1:8032"

// runTest asserts every validation case from the outside; fail exits
// non-zero.
func runTest() {
	// A valid order passes both the decoder and the rules.
	resp, body := post(`{"item":"book","count":2}`)
	if resp.StatusCode != http.StatusOK {
		fail("valid order: got status %d, want 200: %s", resp.StatusCode, body)
	}
	assertBody(body, `{"count":2,"item":"book","order_id":"ord-book"}`)

	// missing item → 400 naming item.
	resp, body = post(`{"count":2}`)
	assertStatus(resp, http.StatusBadRequest, "missing item")
	assertNames(body, "item", "missing item")

	// count out of range → 400 naming count (the handler never ran).
	resp, body = post(`{"item":"book","count":101}`)
	assertStatus(resp, http.StatusBadRequest, "count=101")
	assertNames(body, "count", "count=101")

	// malformed JSON → 400: a decode error, not a rule failure.
	resp, body = post(`{"item":`)
	assertStatus(resp, http.StatusBadRequest, "malformed JSON")
	assertContains(body, "invalid request", "malformed JSON")

	// missing name on the query route → 400 naming name.
	resp, body = get(appBase + "/greet")
	assertStatus(resp, http.StatusBadRequest, "missing name")
	assertNames(body, "name", "missing name")
	resp, body = get(appBase + "/greet?name=world")
	if resp.StatusCode != http.StatusOK {
		fail("/greet?name=world: got status %d, want 200", resp.StatusCode)
	}
	assertBody(body, `{"message":"Hi, world"}`)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// post sends body to /orders and returns the response and its body.
func post(body string) (*http.Response, []byte) {
	resp, err := http.Post(appBase+"/orders", "application/json", strings.NewReader(body)) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("POST /orders %s: %v", body, err)
	}
	return read(resp)
}

func get(url string) (*http.Response, []byte) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("GET %s: %v", url, err)
	}
	return read(resp)
}

func read(resp *http.Response) (*http.Response, []byte) {
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, body
}

func assertStatus(resp *http.Response, want int, what string) {
	if resp.StatusCode != want {
		fail("%s: got status %d, want %d", what, resp.StatusCode, want)
	}
}

// assertNames checks that the 400 body is the validation shape and that
// field is among the fields it names.
func assertNames(body []byte, field, what string) {
	s := string(body)
	if !strings.Contains(s, `"error":"validation failed"`) || !strings.Contains(s, `"field":"`+field+`"`) {
		fail("%s: body %s does not name field %q", what, s, field)
	}
}

func assertContains(body []byte, want, what string) {
	if !strings.Contains(string(body), want) {
		fail("%s: body %s does not contain %q", what, body, want)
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

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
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
