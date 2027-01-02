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
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
	"go-spring.org/stdlib/errutil"
)

const (
	// metricsAddr and metricsPath mirror the native Prometheus agent in
	// conf/api.yaml, which is go-zero's own configuration, not a Go-Spring key.
	metricsAddr = "127.0.0.1:9104"
	metricsPath = "/metrics"
	traceFile   = "traces/traces.json"
)

func init() {
	// The native config file owns the agents; the Server bean only prepares
	// the file the tracing agent writes to. The exporter creates the file but
	// not its directory, and a rerun must not see the previous run's spans.
	gs.Provide(func() StarterGoZeroREST.Server { return apiServer{} }).Name("go-zero-rest")
}

// apiServer prepares the trace file and mounts this example's route on a
// server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	if err := os.MkdirAll(filepath.Dir(traceFile), 0o755); err != nil {
		return nil, err
	}
	if err := os.Remove(traceFile); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	instance.REST.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
	return instance, nil
}

func greet(w http.ResponseWriter, r *http.Request) {
	httpx.OkJson(w, map[string]string{"message": "Hi, " + r.URL.Query().Get("name")})
}

func main() {
	smoke.Run(runTest)
}

// The parameter is what the self-test is given: the address the
// spring.go-zero-rest entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.go-zero-rest.addr}"`
}) {
	for i := 0; i < 3; i++ {
		smoke.Get("http://" + ts.Addr + "/greet?name=world").AssertStatus(http.StatusOK)
	}
	fmt.Println("calls: 3 GET /greet succeeded")

	// ---- metrics: the native Prometheus middleware counted the calls ----
	url := "http://" + metricsAddr + metricsPath
	if err := telemetry.AssertMetrics(url, "http_server_requests_code_total{"); err != nil {
		smoke.Fail("metrics: %v", err)
	}
	body := smoke.Get(url).Body
	for _, want := range []string{
		`method="GET"`,
		`path="/greet"`,
		`code="200"`,
		"http_server_requests_duration_ms_bucket{",
	} {
		if !strings.Contains(body, want) {
			smoke.Fail("metrics: %s does not contain %q", url, want)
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
	smoke.Retry(func() error {
		body, err := os.ReadFile(traceFile)
		if err != nil {
			return err
		}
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
				return nil
			}
		}
		return errutil.Explain(nil, "no /greet server span yet")
	}, 15*time.Second, "tracing: /greet server span in "+traceFile)
}
