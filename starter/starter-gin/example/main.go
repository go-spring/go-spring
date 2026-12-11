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

// Command example is starter-gin's example: two configured instances, each
// assembled through the Driver bean its ${driver} key names — with the bundled
// default and the example's own drivers all registered, an instance with no
// ${driver} key would be ambiguous, so both entries name theirs. The starter
// mounts no routes, so each driver below mounts the example's routes on the engine
// the standard assembly returned. The app self-asserts the routes and exits
// non-zero on failure.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// Each instance names the Driver bean that assembles it, so a process may
	// mix as many drivers as it has kinds of server.
	gs.Provide(func() StarterGin.Driver { return apiDriver{} }).Name("apiDriver").Caller(1)
	gs.Provide(func() StarterGin.Driver { return adminDriver{} }).Name("adminDriver").Caller(1)
}

// apiDriver adds the example's routes to the standard assembly.
type apiDriver struct {
	StarterGin.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	e := svr.Engine()
	e.Use(func(ctx *gin.Context) {
		ctx.Header("X-App", "go-spring")
		ctx.Next()
	})
	e.GET("/echo/:name", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{"message": "Hello, " + ctx.Param("name")})
	})
	e.GET("/greet", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{"message": "Hi, " + ctx.Query("name")})
	})
	return svr, nil
}

// adminDriver replaces the assembly with its own engine and http.Server.
type adminDriver struct{}

func (adminDriver) CreateServer(_ context.Context, _ string, c StarterGin.Config) (*StarterGin.Server, error) {
	e := gin.New()
	e.GET("/health", func(ctx *gin.Context) { ctx.String(http.StatusOK, "ok") })
	return StarterGin.NewServer(e, &http.Server{
		Addr:              c.Addr,
		Handler:           e,
		ReadTimeout:       c.ReadTimeout,
		ReadHeaderTimeout: c.ReadTimeout,
		WriteTimeout:      c.WriteTimeout,
		IdleTimeout:       c.IdleTimeout,
	}, nil), nil
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8001/echo/gin")
}

const appBase = "http://127.0.0.1:8001"

// runTest walks the example's routes; fail exits non-zero.
func runTest() {
	_, body := get(appBase + "/echo/gin")
	assertBody(body, `{"message":"Hello, gin"}`)
	_, body = get(appBase + "/greet?name=world")
	assertBody(body, `{"message":"Hi, world"}`)

	// The instance the named driver assembled: its own route, on its own port,
	// without the api driver's middleware.
	_, body = get("http://127.0.0.1:8002/health")
	assertBody(body, "ok")
}

// get performs the request and fails unless the response is 200.
func get(url string) (*http.Response, []byte) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail("unexpected status for %s: got %d", url, resp.StatusCode)
	}
	// Only the api instance runs the application's middleware.
	if strings.Contains(url, appBase) {
		if got := resp.Header.Get("X-App"); got != "go-spring" {
			fail("missing X-App header on %s: got %q", url, got)
		}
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
