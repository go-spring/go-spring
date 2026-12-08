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

// Command example is gin's example: the application exports the server
// itself and mounts its routes through the RouterRegister it passes to
// StarterGin.NewServer. The starter ships no middleware, so the X-App
// header below is the application's own. The app self-asserts the routes and
// exits non-zero on failure.
package main

import (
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
	// The starter registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.gin.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.gin.server.addr"))
}

// NewServer builds the server from ${spring.gin.server} and mounts the
// example's routes on the engine.
func NewServer(cfg StarterGin.Config) (*StarterGin.Server, error) {
	return StarterGin.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(e *gin.Engine) {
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
