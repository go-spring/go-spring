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
// through the application's RegisterFunc. The starter registers nothing, so
// the RegisterFunc owns the routes. The app self-asserts with a real HTTP
// client and exits non-zero on failure.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/spring/gs"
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

	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} }).Caller(1)
	// The RegisterFunc is a bean whose constructor takes the handler bean, so
	// the routes it mounts use the injected Greeter instead of a package
	// global.
	gs.Provide(func(g *Greeter) StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			routes(s, g)
			return nil
		}
	}).Caller(1)
}

// Greeter is the bean the RegisterFunc injects.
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
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl 'http://127.0.0.1:8888/greet?name=world'")
}

// runTest drives the server on 8888. fail exits non-zero.
func runTest() {
	greetBody := getJSON("http://127.0.0.1:8888/greet?name=world", http.StatusOK)
	fmt.Println("Response:", greetBody)
	if greetBody["message"] != "Hi, world" {
		fail("unexpected greeting: got %q", greetBody["message"])
	}

	// The error renderer chose the status and the body.
	failBody := getJSON("http://127.0.0.1:8888/fail", http.StatusTeapot)
	fmt.Println("Response from /fail:", failBody)
	if failBody["message"] != "greeting refused" {
		fail("unexpected /fail message: got %q", failBody["message"])
	}

	// The native timeout middleware, configured by the file, cuts the call and
	// renders the deadline as 500.
	slowBody := getJSON("http://127.0.0.1:8888/slow", http.StatusInternalServerError)
	fmt.Println("Response from /slow:", slowBody)
}

// getJSON performs one request and asserts both the status and the JSON
// object shape; fail exits non-zero.
func getJSON(url string, wantStatus int) map[string]any {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != wantStatus {
		fail("request %s: got status %d want %d (%s)", url, resp.StatusCode, wantStatus, body)
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		fail("request %s: invalid JSON %q: %v", url, body, err)
	}
	return v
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
