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

// Command example is starter-echo's example: two configured instances served
// by one RegisterFunc bean that dispatches on the instance name it is handed —
// the api instance carries the example's routes and middleware, the admin
// instance only a health route. The app self-asserts the routes and exits
// non-zero on failure.
//
// Contrast with the sibling example (examples/multi-server-named-register),
// which gives each instance its own named RegisterFunc bean.
package main

import (
	"fmt"
	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func init() {
	// One RegisterFunc serves both instances: it names each by the name it is
	// handed, so the entries need no per-instance ${register-func} key.
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(name string, s *StarterEcho.Server) error {
			e := s.Echo()
			switch name {
			case "api":
				e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
					return func(c echo.Context) error {
						c.Response().Header().Set("X-App", "go-spring")
						return next(c)
					}
				})
				e.GET("/echo/:name", func(c echo.Context) error {
					return c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
				})
				e.GET("/greet", func(c echo.Context) error {
					return c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.QueryParam("name")})
				})
			case "admin":
				e.GET("/health", func(c echo.Context) error { return c.String(http.StatusOK, "ok") })
			}
			return nil
		}
	}).Caller(1)
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8023/echo/echo")
}

const (
	apiBase   = "http://127.0.0.1:8023"
	adminBase = "http://127.0.0.1:8024"
)

// runTest walks both instances' routes; fail exits non-zero.
func runTest() {
	_, body := get(apiBase + "/echo/echo")
	assertBody(body, `{"message":"Hello, echo"}`)
	_, body = get(apiBase + "/greet?name=world")
	assertBody(body, `{"message":"Hi, world"}`)

	// The instance the dispatcher assembled from its other branch: its own
	// route, on its own port, without the api instance's middleware.
	_, body = get(adminBase + "/health")
	assertBody(body, "ok")

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// get performs the request and fails unless the response is 200; the api
// instance must also carry the application's middleware header.
func get(url string) (*http.Response, []byte) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		fail("build request %s: %v", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail("unexpected status for %s: got %d", url, resp.StatusCode)
	}
	if strings.HasPrefix(url, apiBase) {
		if got := resp.Header.Get("X-App"); got != "go-spring" {
			fail("missing X-App header on %s: got %q", url, got)
		}
	} else if got := resp.Header.Get("X-App"); got != "" {
		fail("admin instance %s carries the api middleware: X-App %q", url, got)
	}
	return resp, body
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
