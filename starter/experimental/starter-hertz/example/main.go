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

// Command example is starter-hertz's example: the server's own features, plus
// the framework capabilities every starter composes the same way.
//
//   - HERTZ: path parameter routing, query parameter routing, a custom
//     middleware and the built-in middleware (RequestID, SecureHeaders),
//     plus the starter-served /healthz.
//   - GOVERNANCE: an inbound rate-limit rule pushed from conf/admission.properties
//     sheds a concurrent burst on /limited with HTTP 429 (governance.go).
//   - HEALTH: the actuator on :9370 aggregates the readiness/liveness probes.
//   - OBSERVABILITY: OTel traces/metrics always on (exporter=none by default;
//     the "otel" profile exports to Jaeger and scrapes /metrics).
//
// The app self-asserts every item and exits non-zero on failure. No external
// service is required for the base profile.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator" // aggregates health.Indicators on :9370
	StarterHertz "go-spring.org/starter-hertz"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

func init() {
	gs.Provide(&Controller{})
	// Provide a RouterRegister: the starter owns the *server.Hertz and its
	// listener (address from ${spring.hertz.server}); we only wire routes and
	// middleware onto the engine it hands us.
	gs.Provide(func(c *Controller) StarterHertz.RouterRegister {
		return func(h *server.Hertz) {
			// Custom middleware — inject a response header on every request.
			h.Use(func(ctx context.Context, r *app.RequestContext) {
				r.Response.Header.Set("X-App", "go-spring")
				r.Next(ctx)
			})

			// Path parameter + JSON response.
			h.GET("/echo/:name", c.Echo)

			// Query parameter + JSON response.
			h.GET("/greet", c.Greet)

			// A route governed by the inbound rate limit (see governance.go).
			h.GET("/limited", c.Limited)
		}
	})
}

// Controller groups all HTTP handlers used by this example.
type Controller struct{}

// Echo answers with a JSON greeting built from the path parameter "name".
func (c *Controller) Echo(ctx context.Context, r *app.RequestContext) {
	name := r.Param("name")
	r.JSON(consts.StatusOK, map[string]string{"message": "Hello, " + name})
}

// Greet answers with a JSON greeting built from the query parameter "name".
func (c *Controller) Greet(ctx context.Context, r *app.RequestContext) {
	name := r.Query("name")
	r.JSON(consts.StatusOK, map[string]string{"message": "Hi, " + name})
}

// Limited is a plain 200 handler; the inbound rate limit is applied by the
// starter's middleware before it runs, so a burst sees both 200s and 429s.
func (c *Controller) Limited(ctx context.Context, r *app.RequestContext) {
	r.String(consts.StatusOK, "ok")
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8003/echo/hertz")
}

const (
	appBase      = "http://127.0.0.1:8003" // starter-hertz business port
	actuatorBase = "http://127.0.0.1:9370" // starter-actuator management port
)

func runTest() {
	hertzRoutes()
	governance()
	health()
	observability()
}

func hertzRoutes() {
	resp, body := get(appBase + "/echo/hertz")

	if got := resp.Header.Get("X-App"); got != "go-spring" {
		fail("unexpected X-App header: %q", got)
	}
	if rid := resp.Header.Get("X-Request-Id"); rid == "" {
		fail("missing X-Request-Id header")
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		fail("unexpected X-Content-Type-Options header: %q", got)
	}

	var echoMsg map[string]string
	if err := json.Unmarshal(body, &echoMsg); err != nil {
		fail("decode /echo/hertz failed: %v", err)
	}
	if echoMsg["message"] != "Hello, hertz" {
		fail("unexpected /echo/hertz message: %q", echoMsg["message"])
	}

	_, body2 := get(appBase + "/greet?name=world")
	var greetMsg map[string]string
	if err := json.Unmarshal(body2, &greetMsg); err != nil {
		fail("decode /greet failed: %v", err)
	}
	if greetMsg["message"] != "Hi, world" {
		fail("unexpected /greet message: %q", greetMsg["message"])
	}

	_, hbody := get(appBase + "/healthz")
	if string(hbody) != "ok" {
		fail("unexpected /healthz response: %q", hbody)
	}
	fmt.Println("hertz: routing, X-App/X-Request-Id/SecureHeaders middleware, /healthz OK")
}

func governance() {
	const burst = 30
	var ok, limited atomic.Int32
	var wg sync.WaitGroup
	for range burst {
		wg.Go(func() {
			resp, err := http.Get(appBase + "/limited")
			if err != nil {
				fail("limited request: %v", err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			switch resp.StatusCode {
			case http.StatusOK:
				ok.Add(1)
			case http.StatusTooManyRequests:
				limited.Add(1)
			default:
				fail("limited unexpected status %d", resp.StatusCode)
			}
		})
	}
	wg.Wait()
	if ok.Load() == 0 || limited.Load() == 0 {
		fail("inbound rate limit ineffective: ok=%d limited=%d", ok.Load(), limited.Load())
	}
	fmt.Printf("governance: inbound rate limit served=%d rejected with 429=%d\n", ok.Load(), limited.Load())
}

func health() {
	mustStatus(actuatorBase+"/readyz", http.StatusOK)
	mustStatus(actuatorBase+"/health", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")
}

func observability() {
	if err := otelsmoke.Verify(actuatorBase+"/metrics", "go_goroutine_count", "hertz-example"); err != nil {
		fail("%v", err)
	}
}

func get(url string) (*http.Response, []byte) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, body
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("unexpected status for %s: got %d want %d", url, resp.StatusCode, want)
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
