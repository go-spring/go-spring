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

// Command example is hertz's example: the application exports the server
// itself and mounts its routes through the RouterRegister it passes to
// StarterHertz.NewServer. The starter ships no middleware, so the X-App
// header below is the application's own. The app self-asserts the routes and
// exits non-zero on failure.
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

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	// The starter registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.hertz.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.hertz.server.addr"))
}

// NewServer builds the server from ${spring.hertz.server} and mounts the
// example's routes on the engine.
func NewServer(cfg StarterHertz.Config) (*StarterHertz.Server, error) {
	return StarterHertz.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(e *server.Hertz) {
	e.Use(func(ctx context.Context, c *app.RequestContext) {
		c.Header("X-App", "go-spring")
		c.Next(ctx)
	})
	e.GET("/echo/:name", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
	})
	e.GET("/greet", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.Query("name")})
	})
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8003/echo/hertz")
}

const appBase = "http://127.0.0.1:8003"

// runTest walks the example's routes; fail exits non-zero.
func runTest() {
	_, body := get(appBase + "/echo/hertz")
	assertBody(body, `{"message":"Hello, hertz"}`)
	_, body = get(appBase + "/greet?name=world")
	assertBody(body, `{"message":"Hi, world"}`)
}

// get performs the request and fails unless the response is 200 and carries
// the application's X-App header.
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
	if got := resp.Header.Get("X-App"); got != "go-spring" {
		fail("missing X-App header on %s: got %q", url, got)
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
