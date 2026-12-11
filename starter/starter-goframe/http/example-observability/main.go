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

// Command example-observability shows goframe's two observability seams on a
// plain ghttp server: metrics through gmetric + otelmetric and tracing through
// the global OpenTelemetry provider.
//
// Metrics are not a server option. ghttp records request metrics whenever
// gmetric.IsEnabled() is true, which only happens after a global provider is
// installed. Installing an otelmetric provider with a Prometheus reader is
// enough: the metrics created by ghttp at package init are re-initialized by
// the provider, and /metrics then serves the standard Prometheus text format.
//
// Tracing is already wired inside ghttp: NewServer installs a tracing
// middleware that starts a server span per request using
// otel.GetTracerProvider(). When that provider is the default noop one nothing
// is exported; installing an SDK provider with the stdout exporter makes every
// request emit a span, which this example also asserts in-process.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	otelmetric "github.com/gogf/gf/contrib/metric/otelmetric/v2"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gmetric"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func init() {
	// The only Driver bean, so the entry may select it by name.
	gs.Provide(func() StarterGoFrameHTTP.Driver { return observabilityDriver{} }).Name("observabilityDriver")
}

// telemetry holds the providers installed for the process lifetime so the
// example can shut them down after the container, instead of leaking the
// exporters into the test process.
type telemetry struct {
	metrics gmetric.Provider
	traces  *sdktrace.TracerProvider
	spans   *syncBuffer
}

// syncBuffer collects what the stdout exporter writes, so the self-test can
// assert the span without re-reading the process stdout. The exporter may be
// called from server goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// setupTelemetry installs both global providers. It must run before the
// server handles requests; provider construction also re-initializes the
// metrics ghttp created at package init, which is why ordering matters.
func setupTelemetry() (*telemetry, error) {
	exporter, err := prometheus.New(
		prometheus.WithoutCounterSuffixes(),
		prometheus.WithoutUnits(),
	)
	if err != nil {
		return nil, fmt.Errorf("create prometheus exporter: %w", err)
	}
	metricsProvider, err := otelmetric.NewProvider(otelmetric.WithReader(exporter))
	if err != nil {
		return nil, fmt.Errorf("create metrics provider: %w", err)
	}
	// SetAsGlobal both sets gmetric's provider (enabling ghttp metrics) and
	// otel's meter provider.
	metricsProvider.SetAsGlobal()

	spans := &syncBuffer{}
	spanExporter, err := stdouttrace.New(
		// Keep writing to stdout so the smoke script can see the span and the
		// reader can inspect the same bytes.
		stdouttrace.WithWriter(io.MultiWriter(os.Stdout, spans)),
		stdouttrace.WithPrettyPrint(),
		stdouttrace.WithoutTimestamps(),
	)
	if err != nil {
		return nil, fmt.Errorf("create stdout span exporter: %w", err)
	}
	// WithSyncer exports each span when it ends, so the assertion below does
	// not depend on a batching interval.
	traces := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spanExporter))
	otel.SetTracerProvider(traces)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	return &telemetry{metrics: metricsProvider, traces: traces, spans: spans}, nil
}

func (t *telemetry) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if t.traces != nil {
		_ = t.traces.Shutdown(ctx)
	}
	if t.metrics != nil {
		_ = t.metrics.Shutdown(ctx)
	}
}

// observabilityDriver is the standard assembly plus the routes the example
// observes. /metrics is served by the handler otelmetric provides, on the
// same instance, so it also proves that the metric route is instrumented.
type observabilityDriver struct{}

func (observabilityDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr := g.Server(c.Name)
	svr.SetAddr(c.Addr)
	svr.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Write("Hello, observable!")
		})
		group.GET("/metrics", otelmetric.PrometheusHandler)
	})
	return StarterGoFrameHTTP.NewServer(svr), nil
}

const (
	addr = "127.0.0.1:8020"
	base = "http://" + addr
	// requests is how many /hello calls the self-test makes before scraping.
	requests = 3
)

// metricName is the Prometheus name of ghttp's counter. goframe declares
// "http.server.request.total"; the exporter translates dots to underscores and
// WithoutCounterSuffixes() keeps the ".total" from becoming a second "_total".
const metricName = "http_server_request_total"

func main() {
	tel, err := setupTelemetry()
	if err != nil {
		fail("setup telemetry: %v", err)
	}

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(tel)
	}, "curl http://127.0.0.1:8020/hello && curl http://127.0.0.1:8020/metrics")

	tel.shutdown()

	// RunSmoke returns after the container has shut down. The listener must be
	// gone by then, not just the goroutine.
	assertPortClosed(addr)
	fmt.Println("listener is closed after shutdown")
}

// runTest sends traffic, scrapes /metrics, and asserts both the framework
// metric and the trace span produced for the same request.
func runTest(tel *telemetry) {
	if !gmetric.IsEnabled() {
		fail("gmetric is disabled: ghttp would record no request metrics")
	}

	for i := 0; i < requests; i++ {
		status, body := get(base + "/hello")
		assertStatus(status, http.StatusOK)
		assertBody(body, "Hello, observable!")
	}
	fmt.Println("sent", requests, "requests to /hello")

	status, body := get(base + "/metrics")
	assertStatus(status, http.StatusOK)
	assertMetric(body, metricName, `http_route="/hello"`, requests)
	assertContains(body, "http_server_request_duration_bucket")
	assertContains(body, `otel_scope_name="github.com/gogf/gf/v2/net/ghttp.Server"`)
	assertContains(body, "http_server_request_body_size")
	fmt.Println("scraped /metrics:", metricName, "for /hello =", requests)

	// The stdout exporter wrote the same span to os.Stdout and to this buffer
	// synchronously at request end, so it is already complete here.
	span := tel.spans.String()
	if !strings.Contains(span, `"Name": "/hello"`) {
		fail("no /hello span in stdout exporter output: %q", span)
	}
	if !strings.Contains(span, `"SpanKind": 2`) {
		fail("span is not marked as a server span: %q", span)
	}
	fmt.Println("stdout exporter emitted the /hello server span")
}

// assertMetric finds the counter line for route and requires its value.
func assertMetric(body, name, route string, want float64) {
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, name+"{") || !strings.Contains(line, route) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		got, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		if err != nil {
			fail("parse %s value in %q: %v", name, line, err)
		}
		if got != want {
			fail("%s for %s: got %v want %v (%s)", name, route, got, want, line)
		}
		return
	}
	fail("metric %s for %s not found in /metrics output", name, route)
}

func assertContains(body, want string) {
	if !strings.Contains(body, want) {
		fail("/metrics output does not contain %q", want)
	}
}

// get performs the request and returns status and body. It fails only on a
// transport error: non-2xx is a case under test.
func get(url string) (int, string) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own server
	if err != nil {
		fail("request %s: %v", url, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		fail("read %s: %v", url, err)
	}
	return resp.StatusCode, string(body)
}

func assertStatus(got, want int) {
	if got != want {
		fail("unexpected status: got %d want %d", got, want)
	}
}

func assertBody(got, want string) {
	if strings.TrimSpace(got) != want {
		fail("unexpected body: got %q want %q", got, want)
	}
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", addr)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory to the directory where this source file
// resides, so the relative conf directory resolves however the binary is
// launched.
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
