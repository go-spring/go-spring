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

// Command example instruments a hertz server with OpenTelemetry. Observability
// is configured once in spring.observability: starter-otel builds the
// TracerProvider and MeterProvider and installs them as the process globals,
// and starter-actuator serves the Prometheus /metrics scrape endpoint on its
// management port. The application's own line is the HTTP instrumentation.
// Hertz is not a net/http server, so there is no otelhttp to wrap the route
// with: the instrumentation below is written against the OTel API and reads
// those globals — extract, span, metric, inject — in forty lines. No collector
// or docker is needed — traces go to stdout, metrics are scraped in the
// process. The app self-asserts both signals and exits non-zero on failure.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterHertz "go-spring.org/starter-hertz"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const (
	greetRoute = "/api/greet"
	// instrumentation is the name both instruments are created under.
	instrumentation = "go-spring.org/starter-hertz/examples/observability"
)

func init() {
	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(_ string, s *StarterHertz.Server) error {
			s.Hertz().GET(greetRoute, instrument(greetRoute, greet))
			return nil
		}
	}).Caller(1)
}

// instrument wraps a hertz handler with a server span and a request duration
// metric, the two signals an HTTP instrumentation owes. Everything it uses is
// read from the OTel globals starter-otel installed: the propagator, the
// tracer and the meter.
func instrument(route string, next app.HandlerFunc) app.HandlerFunc {
	tracer := otel.Tracer(instrumentation)
	// The same instrument otelhttp records, so the scrape shows the same
	// series on every framework: http.server.request.duration in seconds,
	// labelled with the route.
	duration, _ := otel.Meter(instrumentation).Float64Histogram(
		"http.server.request.duration", metric.WithUnit("s"), metric.WithDescription("Duration of HTTP server requests."))
	prop := otel.GetTextMapPropagator()
	return func(ctx context.Context, c *app.RequestContext) {
		method := string(c.Request.Method())
		// Continue the caller's trace: the W3C traceparent header, read
		// through the propagator the configuration installed.
		ctx = prop.Extract(ctx, requestCarrier{c: c})
		start := time.Now()
		ctx, span := tracer.Start(ctx, method+" "+route,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				attribute.String("http.request.method", method),
				attribute.String("url.path", string(c.Request.URI().Path())),
				attribute.String("http.route", route),
			))
		defer span.End()

		// Return the server span on the response, so the next hop continues
		// from it.
		prop.Inject(ctx, responseCarrier{c: c})
		next(ctx, c)

		status := c.Response.StatusCode()
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		duration.Record(ctx, time.Since(start).Seconds(),
			metric.WithAttributes(
				attribute.String("http.request.method", method),
				attribute.String("http.route", route),
				attribute.Int("http.response.status_code", status),
			))
	}
}

// requestCarrier reads the inbound headers for the propagator.
type requestCarrier struct{ c *app.RequestContext }

func (r requestCarrier) Get(key string) string { return string(r.c.Request.Header.Peek(key)) }
func (r requestCarrier) Keys() []string {
	var keys []string
	r.c.Request.Header.VisitAll(func(k, _ []byte) { keys = append(keys, string(k)) })
	return keys
}
func (requestCarrier) Set(string, string) {}

// responseCarrier writes the outbound headers for the propagator.
type responseCarrier struct{ c *app.RequestContext }

func (r responseCarrier) Get(key string) string { return string(r.c.Response.Header.Peek(key)) }
func (r responseCarrier) Set(key, value string) { r.c.Response.Header.Set(key, value) }
func (r responseCarrier) Keys() []string        { return nil }
func greet(_ context.Context, c *app.RequestContext) {
	c.Data(consts.StatusOK, "application/json; charset=utf-8", []byte(`{"message":"Hi, world"}`+"\n"))
}

func main() {
	gs.RunSmoke(func() {
		time.Sleep(700 * time.Millisecond)
		runTest()
	}, "curl -i http://127.0.0.1:8055/api/greet ; curl -s http://127.0.0.1:9985/metrics | grep http_server")
}

const (
	appBase = "http://127.0.0.1:8055"
	opsBase = "http://127.0.0.1:9985"
)

// traceparentRe matches the W3C header: version-traceid-spanid-flags.
var traceparentRe = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-0[01]$`)

// runTest asserts the trace and the metrics from the outside; fail exits
// non-zero.
func runTest() {
	// Trace propagation: send a traceparent; the response carries one with
	// the same trace id and a different span id — the server continued the
	// caller's trace with a child span.
	in := "00-" + hexID(16) + "-" + hexID(8) + "-01"
	resp, body := get(appBase+greetRoute, map[string]string{"traceparent": in})
	if resp.StatusCode != http.StatusOK {
		fail("GET /api/greet: got status %d, want 200: %s", resp.StatusCode, body)
	}
	if strings.TrimSpace(body) != `{"message":"Hi, world"}` {
		fail("GET /api/greet: got body %s", body)
	}
	inTrace := traceparentRe.FindStringSubmatch(in)
	out := traceparentRe.FindStringSubmatch(resp.Header.Get("traceparent"))
	if out == nil {
		fail("response has no valid traceparent header: %q", resp.Header.Get("traceparent"))
	}
	if out[1] != inTrace[1] {
		fail("trace id: response %s, want the caller's %s", out[1], inTrace[1])
	}
	if out[2] == inTrace[2] {
		fail("span id: response repeats the caller's span %s, want a child span", out[2])
	}
	fmt.Printf("trace: propagated, server span %s under trace %s\n", out[2], out[1])

	// Metrics: every request was counted, labelled with its route.
	const requests = 3
	for range requests {
		if resp, body := get(appBase+greetRoute, nil); resp.StatusCode != http.StatusOK {
			fail("GET /api/greet: got status %d, want 200: %s", resp.StatusCode, body)
		}
	}
	resp, body = get(opsBase+"/metrics", nil)
	if resp.StatusCode != http.StatusOK {
		fail("GET /metrics: got status %d, want 200: %s", resp.StatusCode, body)
	}
	n := routeCount(body, greetRoute)
	if n < requests+1 {
		fail("http_server_request_duration_seconds_count for route %s: got %d, want at least %d\n%s",
			greetRoute, n, requests+1, excerpt(body))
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

func get(url string, headers map[string]string) (*http.Response, string) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("GET %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, string(body)
}

// hexID returns n random bytes as lowercase hex, the shape of a W3C trace or
// span id.
func hexID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		fail("generate id: %v", err)
	}
	return hex.EncodeToString(b)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
