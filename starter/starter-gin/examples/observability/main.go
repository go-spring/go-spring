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

// Command example instruments a gin server with OpenTelemetry. Observability
// is configured once in spring.observability: starter-otel builds the
// TracerProvider and MeterProvider and installs them as the process globals,
// and starter-actuator serves the Prometheus /metrics scrape endpoint on its
// management port. The application's own line is the HTTP instrumentation:
// each route is wrapped in otelhttp's handler, which reads those globals. No
// collector or docker is needed — traces go to stdout, metrics are scraped in
// the process. The app self-asserts both signals and exits non-zero on
// failure.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-actuator"
	StarterGin "go-spring.org/starter-gin"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

const greetRoute = "/api/greet"

func init() {
	gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Wrap the route handler so otelhttp sees the writer Gin uses. otelhttp
	// reads http.route from http.Request.Pattern, which Gin does not set.
	handler := otelhttp.NewHandler(http.HandlerFunc(greet), "GET "+greetRoute)
	s.Engine.GET(greetRoute, gin.WrapH(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Pattern = greetRoute
		handler.ServeHTTP(w, r)
	})))
	return s, nil
}

// greet answers the request and returns the server span's context on the
// response, through the propagator installed by spring.observability — the
// same one that read the caller's traceparent.
func greet(w http.ResponseWriter, r *http.Request) {
	otel.GetTextMapPropagator().Inject(r.Context(), propagation.HeaderCarrier(w.Header()))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"message":"Hi, world"}` + "\n"))
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i http://127.0.0.1:8033/api/greet ; curl -s http://127.0.0.1:9983/metrics | grep http_server")
}

const (
	appBase = "http://127.0.0.1:8033"
	opsBase = "http://127.0.0.1:9983"
)

// traceparentRe matches the W3C header: version-traceid-spanid-flags.
var traceparentRe = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-0[01]$`)

// runTest asserts the trace and the metrics from the outside; fail exits
// non-zero.
func runTest() {
	// Trace propagation: send a traceparent; the response carries one with
	// the same trace id and a different span id — the server continued the
	// caller's trace with a child span.
	in := "00-" + smoke.HexID(16) + "-" + smoke.HexID(8) + "-01"
	req, _ := http.NewRequest(http.MethodGet, appBase+greetRoute, nil)
	req.Header.Set("traceparent", in)
	resp := smoke.Do(req).AssertStatus(http.StatusOK).AssertBody(`{"message":"Hi, world"}`)
	inTrace := traceparentRe.FindStringSubmatch(in)
	out := traceparentRe.FindStringSubmatch(resp.Header.Get("traceparent"))
	if out == nil {
		smoke.Fail("response has no valid traceparent header: %q", resp.Header.Get("traceparent"))
	}
	if out[1] != inTrace[1] {
		smoke.Fail("trace id: response %s, want the caller's %s", out[1], inTrace[1])
	}
	if out[2] == inTrace[2] {
		smoke.Fail("span id: response repeats the caller's span %s, want a child span", out[2])
	}
	fmt.Printf("trace: propagated, server span %s under trace %s\n", out[2], out[1])

	// Metrics: every request was counted, labelled with its route.
	const requests = 3
	for range requests {
		smoke.Get(appBase + greetRoute).AssertStatus(http.StatusOK)
	}
	metrics := smoke.Get(opsBase + "/metrics").AssertStatus(http.StatusOK).Body
	n := routeCount(metrics, greetRoute)
	if n < requests+1 {
		smoke.Fail("http_server_request_duration_seconds_count for route %s: got %d, want at least %d\n%s",
			greetRoute, n, requests+1, excerpt(metrics))
	}
	fmt.Printf("metrics: http_server_request_duration_seconds_count{http_route=%q} = %d\n", greetRoute, n)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// routeCount returns the value of the server request duration count series
// labelled with route, summed over its other labels.
func routeCount(metrics string, route string) int {
	total := 0
	for line := range strings.SplitSeq(metrics, "\n") {
		if !strings.HasPrefix(line, "http_server_request_duration_seconds_count{") || !strings.Contains(line, `http_route="`+route+`"`) {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(line[strings.LastIndexByte(line, ' ')+1:]), 64)
		if err != nil {
			continue
		}
		total += int(v)
	}
	return total
}

func excerpt(b string) string {
	var out []string
	for line := range strings.SplitSeq(b, "\n") {
		if strings.HasPrefix(line, "http_server") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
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
