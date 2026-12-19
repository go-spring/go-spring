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
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/smoke"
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

	smoke.Main(func() {
		smoke.WaitReady(gatewayBase, 5*time.Second)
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
		smoke.Fail("backend listen: %v", err)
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
	resp := do(http.MethodGet, "/api/echo")
	if resp.Status != http.StatusOK || resp.Body != "path=/echo from=gw" {
		smoke.Fail("api route: status=%d body=%q", resp.Status, resp.Body)
	}

	// Unmatched path gets a clean 404 from the gateway itself.
	if resp = do(http.MethodGet, "/nope"); resp.Status != http.StatusNotFound {
		smoke.Fail("unmatched route: expected 404, got %d", resp.Status)
	}
	fmt.Println("gateway: /api/** routed (prefix stripped, X-From injected) and /nope 404 OK")
}

func health() {
	smoke.Get(actuatorBase + "/readyz").AssertStatus(http.StatusOK)
	smoke.Get(actuatorBase + "/health").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")
}

func observability() {
	if err := otelsmoke.Verify(actuatorBase+"/metrics", "go_goroutine_count", "gateway-example"); err != nil {
		smoke.Fail("%v", err)
	}
}

// do sends a body-less request to the gateway and returns its answer.
func do(method, path string) smoke.Resp {
	req, _ := http.NewRequest(method, gatewayBase+path, nil)
	return smoke.Do(req)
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
