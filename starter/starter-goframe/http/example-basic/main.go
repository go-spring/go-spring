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

// Command example is the goframe/http example: two configured instances, each
// assembled through the Driver bean its ${driver} key names. The starter
// registers nothing, so the driver mounts what the example serves.
//
// The two instances show the two customization shapes: apiDriver ADDs to
// DefaultDriver, adminDriver REPLACEs it with a *ghttp.Server it builds itself.
// Both are beans, so the greeting they serve is injected.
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
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// The greeting is a bean so each Driver gets one injected, and the two
	// instances answer differently: that is how the test proves the ${driver}
	// key selected the right Driver bean for each entry.
	gs.Provide(func() *greeter { return &greeter{word: "Hello", tag: "api"} }).Name("apiGreeter").Caller(1)
	gs.Provide(func() *greeter { return &greeter{word: "Admin", tag: "admin"} }).Name("adminGreeter").Caller(1)
	gs.Provide(func(g *greeter) StarterGoFrameHTTP.Driver { return apiDriver{greeter: g} },
		gs.IndexArg(0, gs.TagArg("apiGreeter"))).Name("apiDriver").Caller(1)
	gs.Provide(func(g *greeter) StarterGoFrameHTTP.Driver { return adminDriver{greeter: g} },
		gs.IndexArg(0, gs.TagArg("adminGreeter"))).Name("adminDriver").Caller(1)
}

// greeter is the injected bean: each instance's word and the tag its
// middleware reports.
type greeter struct {
	word string
	tag  string
}

// apiDriver ADDs what the example serves to the standard assembly: it embeds
// DefaultDriver, then mounts one route group with the application's own
// middleware.
type apiDriver struct {
	StarterGoFrameHTTP.DefaultDriver
	greeter *greeter
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The response envelope and the instance tag are the example's own
	// middleware, applied to this group only.
	svr.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse, tagMiddleware(c.Name, d.greeter.tag))
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln("Hello World!")
		})
		// A typed handler: what it returns is wrapped by
		// MiddlewareHandlerResponse into {code,message,data}.
		group.GET("/greet", func(ctx context.Context, req *greetReq) (*greetRes, error) {
			return &greetRes{Message: d.greeter.word + ", " + req.Name + "!"}, nil
		})
	})
	return svr, nil
}

// adminDriver REPLACEs the standard assembly: it builds the *ghttp.Server
// itself and returns it through NewServer. The entry's addr and name still
// drive it, because the driver honors the bound Config.
type adminDriver struct {
	greeter *greeter
}

func (d adminDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr := g.Server(c.Name)
	svr.SetAddr(c.Addr)
	svr.Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse, tagMiddleware(c.Name, d.greeter.tag))
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln(d.greeter.word + " says hello!")
		})
		// The error path: a handler writes a status and its own body, and
		// MiddlewareHandlerResponse leaves an existing buffer untouched.
		group.GET("/error", func(r *ghttp.Request) {
			r.Response.WriteStatus(http.StatusTeapot, `{"code":1001,"message":"teapot"}`)
		})
	})
	return StarterGoFrameHTTP.NewServer(svr), nil
}

// greetReq and greetRes are the typed handler's request and response.
type greetReq struct {
	Name string `v:"required"`
}

type greetRes struct {
	Message string `json:"message"`
}

// tagMiddleware reports which instance and Driver bean answered, so the test
// can tell the two instances apart.
func tagMiddleware(serverName, tag string) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
		r.Response.Header().Set("X-Server-Name", serverName)
		r.Response.Header().Set("X-Server-Tag", tag)
		r.Middleware.Next()
	}
}

const (
	apiBase   = "http://127.0.0.1:8000"
	adminAddr = "127.0.0.1:8010"
	adminBase = "http://" + adminAddr
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8000/hello   # the api instance; :8010 is the admin instance")

	// RunSmoke returns after the container has shut down. The listeners must
	// be gone by then, not just the goroutines.
	assertPortClosed("127.0.0.1:8000")
	assertPortClosed(adminAddr)
	fmt.Println("both listeners are closed after shutdown")
}

// runTest walks both instances; fail exits non-zero.
func runTest() {
	// api: ADD shape, response envelope, injected greeter.
	status, header, body := get(apiBase + "/hello")
	assertStatus(status, http.StatusOK)
	assertBody(body, "Hello World!")
	assertHeader(header, "X-Server-Name", "goframe-http-api")
	assertHeader(header, "X-Server-Tag", "api")

	status, header, body = get(apiBase + "/greet?name=Go-Spring")
	assertStatus(status, http.StatusOK)
	assertHeader(header, "X-Server-Tag", "api")
	if !strings.Contains(body, `"data":{"message":"Hello, Go-Spring!"}`) {
		fail("greet envelope: got %s", body)
	}

	// admin: REPLACE shape, different addr/name/driver, same middleware.
	status, header, body = get(adminBase + "/hello")
	assertStatus(status, http.StatusOK)
	assertBody(body, "Admin says hello!")
	assertHeader(header, "X-Server-Name", "goframe-http-admin")
	assertHeader(header, "X-Server-Tag", "admin")

	// admin: the error path keeps its status and body.
	status, _, body = get(adminBase + "/error")
	assertStatus(status, http.StatusTeapot)
	if !strings.Contains(body, `"message":"teapot"`) {
		fail("error body: got %s", body)
	}
	fmt.Println("error path answered", status, strings.TrimSpace(body))
}

// get performs the request and returns status, headers and body. It fails
// only on a transport error: non-2xx is a case under test.
func get(url string) (int, http.Header, string) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		fail("read %s: %v", url, err)
	}
	return resp.StatusCode, resp.Header, string(body)
}

func assertStatus(got, want int) {
	if got != want {
		fail("unexpected status: got %d want %d", got, want)
	}
}

func assertHeader(h http.Header, key, want string) {
	if got := h.Get(key); got != want {
		fail("header %s: got %q want %q", key, got, want)
	}
}

func assertBody(got string, want string) {
	if strings.TrimSpace(got) != want {
		fail("unexpected body: got %s want %s", got, want)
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
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
