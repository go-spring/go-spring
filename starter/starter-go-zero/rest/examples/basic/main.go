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

// Command example is the go-zero/rest example: one configured server, mounted
// through the application's Server bean. The starter registers nothing, so
// the Server bean owns the routes. The app self-asserts with a real HTTP
// client and exits non-zero on failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// The error renderer is process-wide, as it is in go-zero. A typed
	// business error becomes a JSON body with its own status; anything else
	// becomes a 500 in the same shape.
	httpx.SetErrorHandler(func(err error) (int, any) {
		var be *bizError
		if errors.As(err, &be) {
			return be.code, map[string]any{"code": be.code, "message": be.message}
		}
		return http.StatusInternalServerError, map[string]string{"message": err.Error()}
	})

	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })
	// The Server bean's constructor takes the handler bean, so the routes it
	// mounts use the injected Greeter instead of a package global.
	gs.Provide(func(g *Greeter) StarterGoZeroREST.Server { return &apiServer{g: g} }).Name("go-zero-rest")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct {
	g *Greeter
}

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(instance.REST, d.g)
	return instance, nil
}

// Greeter is the bean the Server bean injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string {
	return g.prefix + ", " + name
}

// bizError is a business failure the example's error renderer knows how to
// turn into a response.
type bizError struct {
	code    int
	message string
}

func (e *bizError) Error() string { return e.message }

// routes owns the route table.
func routes(server *rest.Server, g *Greeter) {
	server.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/greet",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			httpx.OkJson(w, map[string]string{
				"message": g.greet(r.URL.Query().Get("name")),
			})
		},
	})
	server.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/slow",
		Handler: func(w http.ResponseWriter, _ *http.Request) {
			// conf/api.yaml sets Timeout: 200ms, so go-zero's native timeout
			// middleware answers this request before the handler returns.
			time.Sleep(500 * time.Millisecond)
			httpx.OkJson(w, map[string]string{"message": "too late"})
		},
	})
	server.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/fail",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			httpx.ErrorCtx(r.Context(), w, &bizError{
				code:    http.StatusTeapot,
				message: "greeting refused",
			})
		},
	})
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady("http://127.0.0.1:8888", 5*time.Second)
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl 'http://127.0.0.1:8888/greet?name=world'")
}

// runTest drives the server on 8888. fail exits non-zero.
func runTest() {
	greetBody := getJSON("http://127.0.0.1:8888/greet?name=world", http.StatusOK)
	fmt.Println("Response:", greetBody)
	if greetBody["message"] != "Hi, world" {
		smoke.Fail("unexpected greeting: got %q", greetBody["message"])
	}

	// The error renderer chose the status and the body.
	failBody := getJSON("http://127.0.0.1:8888/fail", http.StatusTeapot)
	fmt.Println("Response from /fail:", failBody)
	if failBody["message"] != "greeting refused" {
		smoke.Fail("unexpected /fail message: got %q", failBody["message"])
	}

	// The native timeout middleware, configured by the file, cuts the call and
	// renders the deadline as 500.
	slowBody := getJSON("http://127.0.0.1:8888/slow", http.StatusInternalServerError)
	fmt.Println("Response from /slow:", slowBody)
}

// getJSON performs one request and asserts both the status and the JSON
// object shape.
func getJSON(url string, wantStatus int) map[string]any {
	var v map[string]any
	smoke.Get(url).AssertStatus(wantStatus).JSON(&v)
	return v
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
