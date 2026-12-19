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
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-kratos/kratos/v2/errors"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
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
	gs.Provide(func() *Service { return &Service{} })
	gs.Provide(func(biz *Service) StarterKratosHTTP.Server { return &apiServer{biz} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct {
	biz *Service
}

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	r := s.HTTP.Route("/")
	r.POST("/greet", func(ctx khttp.Context) error {
		var req Request
		if err := json.NewDecoder(ctx.Request().Body).Decode(&req); err != nil {
			return errors.BadRequest("INVALID_JSON", "malformed request body").WithCause(err)
		}
		if err := req.validate(); err != nil {
			return err
		}
		// Past validation: this is the only counter increment.
		d.biz.handled.Add(1)
		return ctx.String(http.StatusOK, fmt.Sprintf("Hello, %s (age %d)", req.Name, req.Age))
	})
	r.GET("/stats", func(ctx khttp.Context) error {
		return ctx.String(http.StatusOK, fmt.Sprintf("handled=%d", d.biz.handled.Load()))
	})
	return s, nil
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "curl -i -X POST -d '{\"name\":\"world\",\"age\":30}' http://127.0.0.1:18221/greet")
}

func runTest() {
	smoke.WaitReady("http://"+addr, 8*time.Second)

	// One valid request reaches the business path.
	resp := smoke.Post("http://"+addr+"/greet", "application/json", `{"name":"world","age":30}`).
		AssertStatus(http.StatusOK).
		AssertBody("Hello, world (age 30)")
	fmt.Println("valid request:", resp.Body)

	// Three invalid requests are rejected before the business counter.
	for _, body := range []string{`{}`, `{"name":"world","age":0}`, `{"name":`} {
		smoke.Post("http://"+addr+"/greet", "application/json", body).AssertStatus(http.StatusBadRequest)
	}
	fmt.Println("three invalid requests arrived as 400")

	// Only the valid request incremented the business counter.
	stats := smoke.Get("http://" + addr + "/stats").AssertStatus(http.StatusOK).AssertBody("handled=1")
	fmt.Println("stats:", stats.Body)

	fmt.Println("SMOKE OK")
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
