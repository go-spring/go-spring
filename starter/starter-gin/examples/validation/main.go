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
// Server. A failed validation is answered as a 400 JSON body naming the
// offending field. The app self-asserts each case and exits non-zero on
// failure.
package main

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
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
	gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Engine.POST("/orders", func(c *gin.Context) {
		var req orderRequest
		// ShouldBindJSON decodes the body and then runs the binding
		// tags; one call covers malformed JSON and rule failures.
		if !bind(c, &req, c.ShouldBindJSON(&req)) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"order_id": "ord-" + req.Item, "item": req.Item, "count": req.Count})
	})
	s.Engine.GET("/greet", func(c *gin.Context) {
		var req greetRequest
		if !bind(c, &req, c.ShouldBindQuery(&req)) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "Hi, " + req.Name})
	})
	return s, nil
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
	smoke.Run(runTest, "curl -i -X POST -d '{\"item\":\"book\",\"count\":2}' http://127.0.0.1:8032/orders ; curl -i -X POST -d '{\"count\":2}' http://127.0.0.1:8032/orders")
}

// runTest asserts every validation case from the outside; a wrong answer
// exits non-zero.
//
// It is given the address spring.gin.api listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.gin.api.addr}"`
}) {
	appBase := "http://" + ts.Addr
	order := func(body string) smoke.Resp { return smoke.Post(appBase+"/orders", "application/json", body) }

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
}

// assertNames checks that the 400 body is the validation shape and that field
// is among the fields it names.
func assertNames(resp smoke.Resp, field string) {
	if !strings.Contains(resp.Body, `"error":"validation failed"`) || !strings.Contains(resp.Body, `"field":"`+field+`"`) {
		smoke.Fail("body %s does not name field %q", resp.Body, field)
	}
}
