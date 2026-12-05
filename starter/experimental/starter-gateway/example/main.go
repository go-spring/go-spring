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

// Command example is starter-gateway's example: config-driven proxying and
// filtering, plus the framework capabilities every starter composes the same
// way (actuator health on :9370, OTel always on with "otel" profile export to
// Jaeger).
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
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-gateway"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

const (
	backendAddr  = "127.0.0.1:19000"
	gatewayBase  = "http://127.0.0.1:9440"
	actuatorBase = "http://127.0.0.1:9370"
)

func main() {
	startBackend()

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "curl -i http://127.0.0.1:9440/api/echo")
}

// startBackend runs a tiny HTTP upstream that reports the path it received and
// the X-From header, then serves asynchronously.
func startBackend() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "path=%s from=%s", r.URL.Path, r.Header.Get("X-From"))
	})
	ln, err := net.Listen("tcp", backendAddr)
	if err != nil {
		fail("backend listen: %v", err)
	}
	go func() { _ = http.Serve(ln, mux) }()
}

func runTest() {
	gatewayRoutes()
	health()
	observability()
}

func gatewayRoutes() {
	// Route under /api/** strips /api and injects X-From before forwarding.
	status, body := do("GET", "/api/echo")
	if status != http.StatusOK || body != "path=/echo from=gw" {
		fail("api route: status=%d body=%q", status, body)
	}

	// Unmatched path gets a clean 404 from the gateway itself.
	status, _ = do("GET", "/nope")
	if status != http.StatusNotFound {
		fail("unmatched route: expected 404, got %d", status)
	}
	fmt.Println("gateway: /api/** routed (prefix stripped, X-From injected) and /nope 404 OK")
}

func health() {
	mustStatus(actuatorBase+"/readyz", http.StatusOK)
	mustStatus(actuatorBase+"/health", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")
}

func observability() {
	if err := otelsmoke.Verify(actuatorBase+"/metrics", "go_goroutine_count", "gateway-example"); err != nil {
		fail("%v", err)
	}
}

func do(method, path string) (int, string) {
	req, err := http.NewRequest(method, gatewayBase+path, nil)
	if err != nil {
		fail("build request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("do %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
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
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Msgf(format, args...))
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
