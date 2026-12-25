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

// Command example is starter-echo's observability example: tracing and
// metrics configured once in spring.observability, with the HTTP server
// instrumented by one middleware the Server bean mounts. Traces go to the
// stdout exporter and metrics are scraped from the actuator's management
// port, so no collector or docker is needed. The app self-asserts trace
// propagation and the per-route request metric, check.sh asserts the exported
// span, and either exits non-zero on failure.
package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/metrics"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterEcho "go-spring.org/starter-echo"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

const (
	// operation names the tracer otelhttp starts server spans with; the span
	// itself is named "<method> <path>" by spanName below.
	operation = "echo-observability"
	// route is the route pattern reported as the http.route attribute.
	route = "/api/greet"
	// requestCount is how many requests the smoke test makes before scraping;
	// check.sh expects one exported server span per request.
	requestCount = 4

	appBase    = "http://127.0.0.1:8042"
	opsBase    = "http://127.0.0.1:9984"
	greetURL   = appBase + route
	metricsURL = opsBase + "/metrics"
)

func init() {
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}

	// otelhttp starts a server span per request, extracts the incoming
	// trace context, records the request metric and reads the OTel
	// globals starter-otel installed. Its constructor returns
	// func(http.Handler) http.Handler, a standard net/http middleware,
	// which echo.WrapMiddleware turns into an echo one.
	//
	// traceparentResponse runs inside that span, so it can stamp the
	// response with the span's own context. This is the example's
	// line, not otelhttp's, and it is what lets a caller correlate the
	// answer with the trace.
	// otelhttp reads http.route from http.Request.Pattern, which Echo does not
	// set. This example has one route, so set its pattern before tracing starts.
	s.Echo.Use(echo.MiddlewareFunc(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if c.Request().URL.Path == route {
				c.Request().Pattern = route
			}
			return next(c)
		}
	}), echo.WrapMiddleware(otelhttp.NewMiddleware(operation,
		otelhttp.WithSpanNameFormatter(spanName))), traceparentResponse)

	s.Echo.GET(route, echo.WrapHandler(http.HandlerFunc(greet)))
	return s, nil
}

func greet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	_, _ = w.Write([]byte(`{"message":"Hi, observed"}` + "\n"))
}

// spanName names a server span after the request: "<method> <path>". The
// middleware runs before Echo routes the request; the example sets
// http.Request.Pattern before tracing so http.route is recorded as well.
func spanName(_ string, r *http.Request) string {
	return r.Method + " " + r.URL.Path
}

// traceparentResponse injects the current span context into the response
// headers through the global propagator (W3C tracecontext by default), so the
// response carries the trace the server span belongs to.
func traceparentResponse(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		otel.GetTextMapPropagator().Inject(c.Request().Context(), propagation.HeaderCarrier(c.Response().Header()))
		return next(c)
	}
}

func main() {
	smoke.Main(func() {
		smoke.WaitReady(appBase, 5*time.Second)
		runTest()
	}, "curl -i -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' http://127.0.0.1:8042/api/greet")
}

// runTest asserts trace propagation and the per-route request metric; fail
// exits non-zero.
func runTest() {
	// Propagation: a caller's traceparent is joined, so the response carries
	// the same trace id, with the server span's own span id.
	inTraceID, inSpanID := smoke.HexID(16), smoke.HexID(8)
	resp := get(greetURL, "00-"+inTraceID+"-"+inSpanID+"-01").
		AssertStatus(http.StatusOK).
		AssertBody(`{"message":"Hi, observed"}`)
	tp := resp.Header.Get("traceparent")
	if !validTraceparent(tp) {
		smoke.Fail("propagation: response traceparent is %q, want a valid W3C traceparent", tp)
	}
	if got := strings.Split(tp, "-")[1]; got != inTraceID {
		smoke.Fail("propagation: response trace id %s, want the request's %s", got, inTraceID)
	}
	if got := strings.Split(tp, "-")[2]; got == inSpanID {
		smoke.Fail("propagation: response span id equals the caller's; no server span was started")
	}

	// Requests without trace context still get a response traceparent: the
	// server started a new trace for each of them.
	for range requestCount - 1 {
		resp = get(greetURL, "").AssertStatus(http.StatusOK)
		if !validTraceparent(resp.Header.Get("traceparent")) {
			smoke.Fail("new trace: response traceparent is %q, want a valid one", resp.Header.Get("traceparent"))
		}
	}

	// Metric: the request counter is aggregated per route and has counted at
	// least the requestCount requests made so far.
	scrape := getMetrics()
	if !metrics.Has(scrape, "http_server_request_duration_seconds_count", map[string]string{"http_route": route}) {
		smoke.Fail("metrics: no http_server_request_duration_seconds_count sample carrying http_route=%q in the scrape:\n%s", route, scrape)
	}
	if total := metrics.Sum(scrape, "http_server_request_duration_seconds_count", map[string]string{"http_route": route}); total < requestCount {
		smoke.Fail("metrics: http_server_request_duration_seconds_count counted %v requests on %s, want at least %d", total, route, requestCount)
	}
	fmt.Printf("metric OK: http_server_request_duration_seconds_count{http_route=%q} = %v\n", route, metrics.Sum(scrape, "http_server_request_duration_seconds_count", map[string]string{"http_route": route}))

}

// get fetches url, sending traceparent as the header unless it is empty.
func get(url, traceparent string) smoke.Resp {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if traceparent != "" {
		req.Header.Set("traceparent", traceparent)
	}
	return smoke.Do(req)
}

// getMetrics scrapes the actuator's /metrics, waiting for the management port
// to answer.
func getMetrics() string {
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := client.Get(metricsURL) //nolint:gosec // the example dials its own server
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				smoke.Fail("metrics: got status %d, want 200", resp.StatusCode)
			}
			return string(b)
		}
		if time.Now().After(deadline) {
			smoke.Fail("metrics: %s never answered: %v", metricsURL, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// validTraceparent checks the W3C shape: version-traceid-spanid-flags, all
// lowercase hex, with neither id all zeroes.
func validTraceparent(tp string) bool {
	p := strings.Split(tp, "-")
	if len(p) != 4 || p[0] != "00" || len(p[1]) != 32 || len(p[2]) != 16 || len(p[3]) != 2 {
		return false
	}
	for _, f := range p[1:] {
		if _, err := hex.DecodeString(f); err != nil || f == strings.Repeat("0", len(f)) {
			return false
		}
	}
	return true
}

// client scrapes /metrics directly, ignoring proxy environment variables.
var client = &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}
