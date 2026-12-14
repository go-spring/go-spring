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

// Command example validates a JSON request before the business code runs.
// Decode errors, missing fields and out-of-range values become native kratos
// errors (400) from the handler; a counter route proves invalid requests never
// reached the business path. The app self-asserts every case.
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
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-kratos/kratos/v2/errors"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

const addr = "127.0.0.1:18221"

// Request is the validated payload.
type Request struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// validate rejects the payloads the example's business rules forbid.
func (r Request) validate() error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.BadRequest("INVALID_ARGUMENT", "name is required")
	}
	if r.Age < 1 || r.Age > 120 {
		return errors.BadRequest("OUT_OF_RANGE", "age must be 1..120")
	}
	return nil
}

// Service counts the requests that passed validation; only those reach it.
type Service struct{ handled atomic.Int64 }

func init() {
	gs.Provide(func() *Service { return &Service{} }).Caller(1)

	gs.Provide(func(biz *Service) StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			r := s.HTTP().Route("/")
			r.POST("/greet", func(ctx khttp.Context) error {
				var req Request
				if err := json.NewDecoder(ctx.Request().Body).Decode(&req); err != nil {
					return errors.BadRequest("INVALID_JSON", "malformed request body").WithCause(err)
				}
				if err := req.validate(); err != nil {
					return err
				}
				// Past validation: this is the only counter increment.
				biz.handled.Add(1)
				return ctx.String(http.StatusOK, fmt.Sprintf("Hello, %s (age %d)", req.Name, req.Age))
			})
			r.GET("/stats", func(ctx khttp.Context) error {
				return ctx.String(http.StatusOK, fmt.Sprintf("handled=%d", biz.handled.Load()))
			})
			return nil
		}
	}).Name("apiRegister").Caller(1)
}

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "curl -i -X POST -d '{\"name\":\"world\",\"age\":30}' http://127.0.0.1:18221/greet")
}

func runTest() {
	// One valid request reaches the business path.
	body, status := post(`{"name":"world","age":30}`)
	if status != http.StatusOK || body != "Hello, world (age 30)" {
		fail("valid request: status %d body %q", status, body)
	}
	fmt.Println("valid request:", body)

	// Three invalid requests are rejected before the business counter.
	cases := []struct{ body, reason string }{
		{`{}`, "name"},
		{`{"name":"world","age":0}`, "age"},
		{`{"name":`, "malformed"},
	}
	for _, c := range cases {
		_, status = post(c.body)
		if status != http.StatusBadRequest {
			fail("invalid request %q: got status %d want 400", c.body, status)
		}
	}
	fmt.Println("three invalid requests arrived as 400")

	// Only the valid request incremented the business counter.
	body, status = get("/stats")
	if status != http.StatusOK || body != "handled=1" {
		fail("GET /stats: status %d body %q, want handled=1", status, body)
	}
	fmt.Println("stats:", body)

	fmt.Println("SMOKE OK")
}

func post(payload string) (string, int) {
	var body string
	var status int
	for start := time.Now(); ; {
		resp, err := http.Post("http://"+addr+"/greet", "application/json", strings.NewReader(payload)) //nolint:gosec // the example dials its own server
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			body, status = string(b), resp.StatusCode
			break
		}
		if time.Since(start) > 8*time.Second {
			fail("POST /greet: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return body, status
}

func get(path string) (string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), resp.StatusCode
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
