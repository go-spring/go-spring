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

// Command basic is the goframe/http example: one configured server whose routes
// and response middleware are mounted by the application's Server bean. The
// bean is injected, so the handler renders the injected Greeter rather than a
// package global. The app self-asserts with a real HTTP client and exits
// non-zero on failure.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })

	// One bean, one instance: the bean carries the entry's name (spring.goframe-http.api)
	// and takes the handler bean, so the routes it mounts use the injected Greeter.
	gs.Provide(func(g *Greeter) StarterGoFrameHTTP.Server { return &apiServer{g: g} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct {
	g *Greeter
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config,
	runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	instance, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		// The response envelope is the application's own middleware.
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln("Hello World!")
		})
		// A standard controller: goframe reflects over the bound struct's
		// (ctx, *Req) (*Res, error) methods and routes each by the g.Meta tag
		// on its request type — the shape `gf gen ctrl` produces. Its result is
		// wrapped by MiddlewareHandlerResponse into {code,message,data}.
		group.Bind(&greetController{g: s.g})
		// The error path keeps its own status and body: an existing
		// response buffer is not re-wrapped.
		group.GET("/fail", func(r *ghttp.Request) {
			r.Response.WriteStatus(http.StatusTeapot, `{"code":1001,"message":"teapot"}`)
		})
	})
	return instance, nil
}

// Greeter is the bean the Server injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string {
	return g.prefix + ", " + name + "!"
}

// greetReq and greetRes are the typed handler's request and response. The
// g.Meta tag is goframe's route declaration: binding the controller reflects
// over its (ctx, *Req) (*Res, error) methods and wires each to the path on its
// request type — the shape `gf gen ctrl` produces.
type greetReq struct {
	g.Meta `path:"/greet" method:"get"`
	Name   string `v:"required"`
}

type greetRes struct {
	Message string `json:"message"`
}

// greetController is bound with group.Bind in the Server bean; its one method
// serves GET /greet and renders the injected Greeter.
type greetController struct {
	g *Greeter
}

func (c *greetController) Greet(_ context.Context, req *greetReq) (*greetRes, error) {
	return &greetRes{Message: c.g.greet(req.Name)}, nil
}

const (
	addr = "127.0.0.1:18080"
	base = "http://" + addr
)

func main() {
	smoke.Main(func() {
		smoke.WaitReady(base, 5*time.Second)
		runTest()
	}, "curl http://127.0.0.1:18080/hello && curl 'http://127.0.0.1:18080/greet?name=Go-Spring'")

	// smoke.Main returns after the container has shut down. The listener must be
	// gone by then, not just the goroutine.
	smoke.AssertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

func runTest() {
	smoke.Get(base + "/hello").
		AssertStatus(http.StatusOK).
		AssertBody("Hello World!")

	resp := smoke.Get(base + "/greet?name=Go-Spring").AssertStatus(http.StatusOK)
	if !strings.Contains(resp.Body, `"data":{"message":"Hello, Go-Spring!"}`) {
		smoke.Fail("greet envelope: got %s", resp.Body)
	}
	fmt.Println("typed handler envelope:", strings.TrimSpace(resp.Body))

	resp = smoke.Get(base + "/fail").AssertStatus(http.StatusTeapot)
	if !strings.Contains(resp.Body, `"message":"teapot"`) {
		smoke.Fail("error body: got %s", resp.Body)
	}
	fmt.Println("error path answered:", resp.Status, strings.TrimSpace(resp.Body))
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
}
