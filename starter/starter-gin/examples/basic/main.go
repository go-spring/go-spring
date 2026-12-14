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

// Command example is the simplest starter-gin example: one configured
// instance, one RegisterFunc bean, two routes. The starter owns the listener;
// the bean mounts the routes on the engine it is handed. The app self-asserts
// both routes and exits non-zero on failure.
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
	// One bean, one instance: the entry needs no register-func key, because an
	// empty key means the single RegisterFunc bean in the container.
	gs.Provide(func() StarterGin.RegisterFunc {
		return func(_ string, s *StarterGin.Server) error {
			e := s.Engine()
			e.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
			e.GET("/echo/:name", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{"message": "Hello, " + c.Param("name")})
			})
			return nil
		}
	}).Caller(1)
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8020/ping")
}

const appBase = "http://127.0.0.1:8020"

// runTest walks the example's routes; fail exits non-zero.
func runTest() {
	_, body := get(appBase + "/ping")
	assertBody(body, "pong")
	_, body = get(appBase + "/echo/gin")
	assertBody(body, `{"message":"Hello, gin"}`)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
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
