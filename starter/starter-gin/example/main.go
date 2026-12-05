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

// Command example is starter-gin's example: the server's own features, plus
// the framework capabilities every starter composes the same way.
//
//   - GIN: path parameter routing, query parameter routing, a custom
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

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator" // aggregates health.Indicators on :9370
	StarterGin "go-spring.org/starter-gin"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

func init() {
	gs.Provide(&Controller{})
	// Provide a RouterRegister: the starter owns the *gin.Engine and its HTTP
	// server (address from ${spring.gin.server}); we only wire routes and
	// middleware onto the engine it hands us.
	gs.Provide(func(c *Controller) StarterGin.RouterRegister {
		return func(e *gin.Engine) {
			// Custom middleware — stamp an application-level header on every
			// response so callers can identify the service.
			e.Use(func(ctx *gin.Context) {
				ctx.Header("X-App", "go-spring")
			})

			// Path parameter + JSON response.
			e.GET("/echo/:name", c.Echo)

			// Query-parameter handler.
			e.GET("/greet", c.Greet)

			// A route governed by the inbound rate limit (see governance.go).
			e.GET("/limited", c.Limited)
		}
	})
}

// Controller holds the gin handlers.
type Controller struct{}

// Echo returns a JSON greeting using the `:name` path parameter.
func (c *Controller) Echo(ctx *gin.Context) {
	name := ctx.Param("name")
	ctx.JSON(http.StatusOK, gin.H{"message": "Hello, " + name})
}

// Greet returns a JSON greeting using the `name` query parameter.
func (c *Controller) Greet(ctx *gin.Context) {
	name := ctx.Query("name")
	ctx.JSON(http.StatusOK, gin.H{"message": "Hi, " + name})
}

// Limited is a plain 200 handler; the inbound rate limit is applied by the
// starter's middleware before it runs, so a burst sees both 200s and 429s.
func (c *Controller) Limited(ctx *gin.Context) {
	ctx.String(http.StatusOK, "ok")
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl http://127.0.0.1:8001/echo/gin")
}

const (
	appBase      = "http://127.0.0.1:8001" // starter-gin business port
	actuatorBase = "http://127.0.0.1:9370" // starter-actuator management port
)

// runTest walks the example's capabilities in order; fail exits non-zero.
func runTest() {
	ginRoutes()
	governance()
	health()
	observability()
}

// ginRoutes exercises routing, the custom middleware and the built-ins.
func ginRoutes() {
	resp, body := get(appBase + "/echo/gin")

	if got := resp.Header.Get("X-App"); got != "go-spring" {
		fail("unexpected X-App header: %q", got)
	}
	if rid := resp.Header.Get("X-Request-Id"); rid == "" {
		fail("missing X-Request-Id header")
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		fail("unexpected X-Content-Type-Options header: %q", got)
	}

	var echoResp map[string]string
	if err := json.Unmarshal(body, &echoResp); err != nil {
		fail("invalid JSON from /echo/:name: %v", err)
	}
	if echoResp["message"] != "Hello, gin" {
		fail("unexpected /echo/:name message: %q", echoResp["message"])
	}

	_, body = get(appBase + "/greet?name=world")
	var greetResp map[string]string
	if err := json.Unmarshal(body, &greetResp); err != nil {
		fail("invalid JSON from /greet: %v", err)
	}
	if greetResp["message"] != "Hi, world" {
		fail("unexpected /greet message: %q", greetResp["message"])
	}

	_, body = get(appBase + "/healthz")
	if string(body) != "ok" {
		fail("unexpected /healthz response: %q", body)
	}
	fmt.Println("gin: routing, X-App/X-Request-Id/SecureHeaders middleware, /healthz OK")
}

// governance proves the inbound rate-limit rule in conf/admission.properties
// governs this server: a concurrent burst on /limited overflows the queue and
// is partly shed with HTTP 429.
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

// health proves the actuator serves the probes on its management port.
func health() {
	mustStatus(actuatorBase+"/readyz", http.StatusOK)
	mustStatus(actuatorBase+"/health", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")
}

// observability proves the OTel providers are live: /metrics on the actuator
// exposes the Go runtime metrics. Under the "otel" profile it also flushes the
// batch processor and checks Jaeger.
func observability() {
	if err := otelsmoke.Verify(actuatorBase+"/metrics", "go_goroutine_count", "gin-example"); err != nil {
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
