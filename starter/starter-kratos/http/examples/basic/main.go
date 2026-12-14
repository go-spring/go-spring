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

// Command example is the basic kratos HTTP example: one configured server and
// one RegisterFunc that mounts a route through the native kratos Router. The
// handler bean is injected, so the bean graph reaches the native server through
// the starter. The app self-asserts with a real HTTP client.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/go-kratos/kratos/v2/errors"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

const addr = "127.0.0.1:18201"

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} }).Caller(1)

	// The RegisterFunc is required: without it the configured entry fails at
	// dependency resolution. It receives the live starter Server and mounts
	// routes on the native kratos HTTP server through s.HTTP().
	gs.Provide(func(g *Greeter) StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			s.HTTP().Route("/").GET("/greet", func(ctx khttp.Context) error {
				name := ctx.Query().Get("name")
				if name == "" {
					return errors.BadRequest("INVALID_ARGUMENT", "name is required")
				}
				return ctx.String(http.StatusOK, g.greet(name))
			})
			return nil
		}
	}).Name("apiRegister").Caller(1)
}

// Greeter is the bean the RegisterFunc injects.
type Greeter struct{ prefix string }

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name }

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "curl 'http://127.0.0.1:18201/greet?name=world'")
}

func runTest() {
	body, status := get("/greet?name=world")
	if status != http.StatusOK || body != "Hello, world" {
		fail("GET /greet?name=world: status %d body %q", status, body)
	}
	fmt.Println("greeting:", body)

	// A business error is a native kratos error: the server's default error
	// encoder turns it into the documented JSON shape and status.
	_, status = get("/greet")
	if status != http.StatusBadRequest {
		fail("GET /greet: got status %d want 400", status)
	}
	fmt.Println("missing name arrived as 400")

	fmt.Println("SMOKE OK")
}

func get(path string) (string, int) {
	var body string
	var status int
	for start := time.Now(); ; {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+addr+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			body, status = string(b), resp.StatusCode
			break
		}
		if time.Since(start) > 8*time.Second {
			fail("GET %s: %v", path, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return body, status
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
