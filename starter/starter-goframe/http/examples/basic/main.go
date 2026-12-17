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
// and response middleware are mounted by the application's Driver. The
// Driver is an injected bean, so the handler renders the injected
// Greeter rather than a package global. The app self-asserts with a real HTTP
// client and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })

	// The Driver is a bean whose constructor takes the handler bean, so
	// the routes it mounts use the injected Greeter.
	gs.Provide(func(g *Greeter) StarterGoFrameHTTP.Driver { return &apiDriver{g: g} }).Name("api")
}

// Greeter is the bean the Driver injects.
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

// greetController is bound with group.Bind in the Driver; its one method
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
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:18080/hello && curl 'http://127.0.0.1:18080/greet?name=Go-Spring'")

	// RunSmoke returns after the container has shut down. The listener must be
	// gone by then, not just the goroutine.
	assertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest walks the three response shapes; fail exits non-zero.
func runTest() {
	status, body := get(base + "/hello")
	assertStatus(status, http.StatusOK)
	assertBody(body, "Hello World!")

	status, body = get(base + "/greet?name=Go-Spring")
	assertStatus(status, http.StatusOK)
	if !strings.Contains(body, `"data":{"message":"Hello, Go-Spring!"}`) {
		fail("greet envelope: got %s", body)
	}
	fmt.Println("typed handler envelope:", strings.TrimSpace(body))

	status, body = get(base + "/fail")
	assertStatus(status, http.StatusTeapot)
	if !strings.Contains(body, `"message":"teapot"`) {
		fail("error body: got %s", body)
	}
	fmt.Println("error path answered:", status, strings.TrimSpace(body))
}

func get(url string) (int, string) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		fail("read %s: %v", url, err)
	}
	return resp.StatusCode, string(body)
}

func assertStatus(got, want int) {
	if got != want {
		fail("unexpected status: got %d want %d", got, want)
	}
}

func assertBody(got, want string) {
	if strings.TrimSpace(got) != want {
		fail("unexpected body: got %q want %q", got, want)
	}
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", addr)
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
}
