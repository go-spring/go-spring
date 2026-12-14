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

// Command examples/observability shows go-zero's two built-in agents on a REST
// server, configured only by conf/api.yaml:
//
//   - metrics: the Prometheus middleware counts requests by path, method and
//     code, and the prometheus agent serves them on its own port.
//   - tracing: the trace middleware opens a server span per request, and the
//     file batcher writes each span as JSON, so no collector is needed.
//
// The app makes real calls, scrapes the metrics endpoint, reads the span back
// and exits non-zero on failure.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

const (
	addr        = "127.0.0.1:8888"
	metricsAddr = "127.0.0.1:9104"
	metricsPath = "/metrics"
	traceFile   = "traces/traces.json"
)

func init() {
	// The native config file owns the agents; OptionsFunc only prepares the
	// file the tracing agent writes to. The exporter creates the file but not
	// its directory, and a rerun must not see the previous run's spans.
	gs.Provide(func() StarterGoZeroREST.OptionsFunc {
		return func(StarterGoZeroREST.Config) ([]rest.RunOption, error) {
			if err := os.MkdirAll(filepath.Dir(traceFile), 0o755); err != nil {
				return nil, err
			}
			if err := os.Remove(traceFile); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			return nil, nil
		}
	}).Caller(1)

	gs.Provide(func() StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
			return nil
		}
	}).Caller(1)
}

func greet(w http.ResponseWriter, r *http.Request) {
	httpx.OkJson(w, map[string]string{"message": "Hi, " + r.URL.Query().Get("name")})
}

func main() {
	gs.RunSmoke(func() {
		waitForServer()
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl 127.0.0.1:9104/metrics")
}

func runTest() {
	for i := 0; i < 3; i++ {
		resp, err := http.Get("http://" + addr + "/greet?name=world")
		if err != nil {
			fail("call /greet: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fail("call /greet: got status %d (%s)", resp.StatusCode, body)
		}
	}
	fmt.Println("calls: 3 GET /greet succeeded")

	// ---- metrics: the native Prometheus middleware counted the calls ----
	body, err := getBody("http://" + metricsAddr + metricsPath)
	if err != nil {
		fail("scrape metrics: %v", err)
	}
	for _, want := range []string{
		"http_server_requests_code_total{",
		`method="GET"`,
		`path="/greet"`,
		`code="200"`,
		"http_server_requests_duration_ms_bucket{",
	} {
		if !strings.Contains(body, want) {
			fail("metrics: %s does not contain %q", metricsAddr+metricsPath, want)
		}
	}
	fmt.Println("metrics: native Prometheus middleware counted GET /greet 200")

	// ---- tracing: the file batcher wrote the request's server span ----
	checkTrace()
}

// spanRecord is the subset of the exporter's JSON this example asserts. The
// REST trace middleware names the span after the route path and uses the
// server span kind (2).
type spanRecord struct {
	Name        string `json:"Name"`
	SpanContext struct {
		TraceID string `json:"TraceID"`
	} `json:"SpanContext"`
	SpanKind int `json:"SpanKind"`
}

func checkTrace() {
	for start := time.Now(); ; {
		body, err := os.ReadFile(traceFile)
		if err == nil {
			for _, line := range strings.Split(string(body), "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				var s spanRecord
				if err := json.Unmarshal([]byte(line), &s); err != nil {
					continue
				}
				if s.Name == "/greet" && s.SpanContext.TraceID != "" && s.SpanKind == 2 {
					fmt.Println("tracing: the file batcher wrote the /greet server span")
					return
				}
			}
			err = fmt.Errorf("no /greet server span yet")
		}
		if time.Since(start) > 15*time.Second {
			fail("tracing: %s: %v", traceFile, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func getBody(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func waitForServer() {
	deadline := time.Now().Add(8 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/greet")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			fail("server did not become ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to this source file's directory, so relative
// config loading works from any cwd.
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
