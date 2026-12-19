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

// Command example binds and validates requests with hertz's own machinery. The
// starter validates nothing: binding (the vd-tagged struct and hertz's binder)
// and the rules (go-tagexpr expressions in the `vd` tags) are the framework's,
// and they live in the Server bean. A failed validation is answered as a 400
// JSON body naming the offending field. The app self-asserts each case and
// exits non-zero on failure.
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server/binding"
	"github.com/cloudwego/hertz/pkg/common/utils"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHertz "go-spring.org/starter-hertz"
)

// orderRequest is the body of POST /orders. json is the wire name; vd holds
// go-tagexpr expressions, and msg is what the failure reports.
type orderRequest struct {
	Item  string `json:"item" vd:"len($) > 0 && len($) <= 32; msg:'required, at most 32 characters'"`
	Count int    `json:"count" vd:"$ > 0 && $ <= 100; msg:'must be 1..100'"`
}

// greetRequest is the query of GET /greet.
type greetRequest struct {
	Name string `query:"name" vd:"len($) > 0 && len($) <= 32; msg:'required'"`
}

// fieldError is one failing field in the 400 body.
type fieldError struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
}

// ruleFailure is the error the validator reports for a failed vd expression.
// Hertz's own error type lives in an internal package, so the binder is built
// with an error factory that returns this one: the handler then branches on a
// type, never on a message string.
type ruleFailure struct {
	path string
	rule string
}

func (e *ruleFailure) Error() string { return "invalid parameter: " + e.path }

// binder is hertz's default binder with the validator's error replaced. Its
// two steps are called separately (Bind, then Validate), which is how a decode
// failure is told apart from a rule failure.
var binder = binding.NewDefaultBinder(&binding.BindConfig{
	ValidatorFunc: binding.MakeValidatorFunc(binding.NewValidator(&binding.ValidateConfig{
		ErrFactory: func(failPath, msg string) error {
			return &ruleFailure{path: failPath, rule: msg}
		},
	})),
})

func init() {
	gs.Provide(func() StarterHertz.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHertz.Config, runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	s, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Hertz.POST("/orders", func(_ context.Context, c *app.RequestContext) {
		var req orderRequest
		// Bind decodes the body into req; Validate then runs the vd
		// tags. Two calls, because the error of each means a
		// different thing to the caller.
		if err := binder.Bind(&c.Request, &req, c.Params); err != nil {
			invalidRequest(c, err)
			return
		}
		if err := binder.Validate(&c.Request, &req); err != nil {
			validationFailed(c, &req, err)
			return
		}
		c.JSON(http.StatusOK, utils.H{"order_id": "ord-" + req.Item, "item": req.Item, "count": req.Count})
	})
	s.Hertz.GET("/greet", func(_ context.Context, c *app.RequestContext) {
		var req greetRequest
		if err := binder.Bind(&c.Request, &req, c.Params); err != nil {
			invalidRequest(c, err)
			return
		}
		if err := binder.Validate(&c.Request, &req); err != nil {
			validationFailed(c, &req, err)
			return
		}
		c.JSON(http.StatusOK, utils.H{"message": "Hi, " + req.Name})
	})
	return s, nil
}

// invalidRequest answers a decode error: the body or the query could not be
// read into the struct at all, so there is no field to name.
func invalidRequest(c *app.RequestContext, err error) {
	c.JSON(http.StatusBadRequest, utils.H{"error": "invalid request", "detail": err.Error()})
}

// validationFailed answers a rule failure with the fields it names. The
// validator reports the Go field path (Item); wireName maps it back to the key
// the caller wrote (item), read from the struct tag.
func validationFailed(c *app.RequestContext, req any, err error) {
	var failure *ruleFailure
	if !errors.As(err, &failure) {
		invalidRequest(c, err)
		return
	}
	c.JSON(http.StatusBadRequest, utils.H{
		"error":  "validation failed",
		"fields": []fieldError{{Field: wireName(req, failure.path), Rule: failure.rule}},
	})
}

// wireName returns the key the caller used for the struct field name: the
// first name in its json, query or form tag, falling back to the Go name.
func wireName(req any, field string) string {
	t := reflect.TypeOf(req)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t != nil && t.Kind() == reflect.Struct {
		if f, ok := t.FieldByName(field); ok {
			for _, tag := range []string{"json", "query", "form"} {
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
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i -X POST -d '{\"item\":\"book\",\"count\":2}' http://127.0.0.1:8054/orders ; curl -i -X POST -d '{\"count\":2}' http://127.0.0.1:8054/orders")
}

const appBase = "http://127.0.0.1:8054"

// runTest asserts every validation case from the outside; a wrong answer
// exits non-zero.
func runTest() {
	// A valid order passes both the decoder and the rules.
	order(`{"item":"book","count":2}`).AssertStatus(http.StatusOK).
		AssertBody(`{"count":2,"item":"book","order_id":"ord-book"}`)

	// missing item → 400 naming item.
	assertNames(order(`{"count":2}`).AssertStatus(http.StatusBadRequest), "item")

	// count out of range → 400 naming count (the handler never ran).
	assertNames(order(`{"item":"book","count":101}`).AssertStatus(http.StatusBadRequest), "count")

	// malformed JSON → 400: a decode error, not a rule failure.
	malformed := order(`{"item":`).AssertStatus(http.StatusBadRequest).Body
	if !strings.Contains(malformed, "invalid request") {
		smoke.Fail("body %s does not contain %q", malformed, "invalid request")
	}

	// missing name on the query route → 400 naming name.
	assertNames(smoke.Get(appBase+"/greet").AssertStatus(http.StatusBadRequest), "name")
	smoke.Get(appBase + "/greet?name=world").AssertStatus(http.StatusOK).AssertBody(`{"message":"Hi, world"}`)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// order posts body to /orders.
func order(body string) smoke.Resp {
	return smoke.Post(appBase+"/orders", "application/json", body)
}

// assertNames checks that the 400 body is the validation shape and that field
// is among the fields it names.
func assertNames(resp smoke.Resp, field string) {
	if !strings.Contains(resp.Body, `"error":"validation failed"`) || !strings.Contains(resp.Body, `"field":"`+field+`"`) {
		smoke.Fail("body %s does not name field %q", resp.Body, field)
	}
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
