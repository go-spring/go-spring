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

// Command middleware is the goframe/http middleware example. The starter
// installs nothing: the Server bean owns the chain. It shows request-id and
// CORS middleware that add response headers, and goframe's native recovery
// turning a route panic into a 500 without taking the server down.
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

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// The single Server mounts the example's own middleware chain and
	// routes. ghttp recovers a panic at the route level itself, so the example
	// does not install a redundant recovery middleware; it only proves the
	// native recovery keeps the server alive.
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
		group.Middleware(requestID, cors)
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Write("Hello, middleware!")
		})
		group.GET("/panic", func(r *ghttp.Request) {
			panic("boom")
		})
	})
	return s, nil
}

// requestID adds a stable request identifier. A real application would
// generate one per request.
func requestID(r *ghttp.Request) {
	r.Response.Header().Set("X-Request-Id", "req-1")
	r.Middleware.Next()
}

// cors adds a permissive CORS header.
func cors(r *ghttp.Request) {
	r.Response.Header().Set("Access-Control-Allow-Origin", "*")
	r.Middleware.Next()
}

const (
	addr = "127.0.0.1:18082"
	base = "http://" + addr
)

func main() {
	smoke.Main(func() {
		smoke.WaitReady(base, 5*time.Second)
		runTest()
	}, "curl -i http://127.0.0.1:18082/hello && curl -i http://127.0.0.1:18082/panic")

	smoke.AssertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

func runTest() {
	resp := smoke.Get(base+"/hello").
		AssertStatus(http.StatusOK).
		AssertBody("Hello, middleware!").
		AssertHeader("X-Request-Id", "req-1").
		AssertHeader("Access-Control-Allow-Origin", "*")
	fmt.Println("middleware headers:", resp.Header.Get("X-Request-Id"), resp.Header.Get("Access-Control-Allow-Origin"))

	resp = smoke.Get(base + "/panic").AssertStatus(http.StatusInternalServerError)
	if !strings.Contains(resp.Body, "exception recovered") {
		smoke.Fail("panic body: got %q", resp.Body)
	}
	fmt.Println("native recovery answered:", resp.Status, strings.TrimSpace(resp.Body))

	// The panic did not take the server down.
	smoke.Get(base + "/hello").
		AssertStatus(http.StatusOK).
		AssertBody("Hello, middleware!")
	fmt.Println("server still serving after the panic")
}

// init sets the working directory to the directory where this source file
// resides, so conf/app.properties resolves however the binary is launched.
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
