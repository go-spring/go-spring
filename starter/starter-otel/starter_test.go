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

package StarterOTel

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-otel/metric"
	"go-spring.org/starter-otel/trace"
	"go-spring.org/stdlib/testing/assert"
	runtimemetrics "go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// readySignal marks readiness immediately.
type readySignal struct{}

func (readySignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// TestRuntimeMetricsExposed is a self-contained smoke test (no docker): it
// builds the pull-based prometheus MeterProvider the starter uses, runs the
// dedicated scrape server bean the starter registers when metrics.port>0,
// starts Go runtime instrumentation against the provider, then scrapes the
// endpoint and asserts the runtime metrics actually render. This is the
// behaviour setup() wires up when
// ${spring.observability.metrics.runtime.enable} is true — proving runtime.*
// metrics reach the exporter with zero per-project code.
func TestRuntimeMetricsExposed(t *testing.T) {
	cfg := metric.MetricsConfig{
		Enable:   true,
		Exporter: "prometheus",
		Port:     19099,
		Path:     "/metrics",
	}

	res, err := trace.NewResource("runtime-smoke")
	assert.Error(t, err).Nil()

	mp, ps, err := metric.NewMeterProvider(context.Background(), cfg, res)
	assert.Error(t, err).Nil()
	assert.That(t, ps).NotNil()
	assert.That(t, ps.Handler).NotNil()

	srv := newScrapeServer(cfg.Port, cfg.Path, ps.Handler)
	runDone := make(chan error, 1)
	go func() { runDone <- srv.Run(context.Background(), readySignal{}) }()
	defer func() {
		_ = srv.Stop(context.Background())
		_ = mp.Shutdown(context.Background())
		select {
		case err := <-runDone:
			assert.Error(t, err).Nil()
		case <-time.After(2 * time.Second):
			t.Error("scrape server Run did not return after Stop")
		}
	}()

	err = runtimemetrics.Start(runtimemetrics.WithMeterProvider(mp))
	assert.Error(t, err).Nil()

	// The scrape server binds asynchronously and the async runtime callbacks
	// only fire on collection, so poll the endpoint until goroutine metrics
	// appear rather than assuming the first request is ready.
	url := fmt.Sprintf("http://127.0.0.1:%d%s", cfg.Port, cfg.Path)
	var body string
	for range 30 {
		resp, err := http.Get(url)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			body = string(b)
			if strings.Contains(body, "go_goroutine_count") {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	// go_goroutine_count is always > 0 and go_processor_limit mirrors GOMAXPROCS
	// — both are stable proof that the Go runtime feed is live on the endpoint.
	assert.String(t, body).Contains("go_goroutine_count")
	assert.String(t, body).Contains("go_processor_limit")
}

// TestScrapeServerRegisteredAsGSServer pins the startup wiring: with the
// prometheus exporter and port>0, setupMetrics registers the dedicated scrape
// server as a gs.Server bean, so the container runs it and /metrics answers.
func TestScrapeServerRegisteredAsGSServer(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.observability.trace.exporter", "none")
		app.Property("spring.observability.metrics.exporter", "prometheus")
		app.Property("spring.observability.metrics.port", "19098")
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		var scrape *scrapeServer
		for _, sv := range s.Servers {
			if v, ok := sv.(*scrapeServer); ok {
				scrape = v
			}
		}
		if scrape == nil {
			t.Fatal("prometheus scrape server must be registered as a gs.Server when metrics.port>0")
		}
		var body string
		for range 30 {
			resp, err := http.Get("http://127.0.0.1:19098/metrics")
			if err == nil {
				b, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				body = string(b)
				if strings.Contains(body, "go_goroutine_count") {
					break
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		assert.String(t, body).Contains("go_goroutine_count")
	})
}

// TestScrapeServerAbsentWhenPortZero pins the switch: port=0 serves /metrics
// only through the actuator mount, with no dedicated server bean.
func TestScrapeServerAbsentWhenPortZero(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.observability.trace.exporter", "none")
		app.Property("spring.observability.metrics.exporter", "prometheus")
		app.Property("spring.observability.metrics.port", "0")
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		for _, sv := range s.Servers {
			if _, ok := sv.(*scrapeServer); ok {
				t.Fatal("scrape server must not be registered when metrics.port=0")
			}
		}
	})
}

// TestScrapeServerBindFailure pins the bind-failure path: a port that is
// already in use fails Run, and Stop remains safe afterwards.
func TestScrapeServerBindFailure(t *testing.T) {
	// Hold the wildcard port the scrape server binds (":<port>"), so its
	// net.Listen fails instead of racing a loopback-only bind.
	ln, err := net.Listen("tcp", ":0")
	assert.Error(t, err).Nil()
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	srv := newScrapeServer(port, "/metrics", http.NotFoundHandler())
	if err := srv.Run(context.Background(), readySignal{}); err == nil {
		t.Fatal("Run must fail when the configured port is already bound")
	}
	assert.Error(t, srv.Stop(context.Background())).Nil()
}

// captureExporter collects ended spans so a test can inspect their attributes.
type captureExporter struct {
	mu    sync.Mutex
	spans []sdktrace.ReadOnlySpan
}

func (e *captureExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.spans = append(e.spans, spans...)
	return nil
}

func (e *captureExporter) Shutdown(context.Context) error { return nil }

func (e *captureExporter) collected() []sdktrace.ReadOnlySpan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]sdktrace.ReadOnlySpan(nil), e.spans...)
}

// TestLoadTestHookRegistersProcessor pins the wiring: setupTrace registers the
// otel.load-test-hook bean with the provider, and the hook adds the load-test
// span processor built from the container's traffic.Propagator bean, so a span
// of a load-test request carries load_test=true.
func TestLoadTestHookRegistersProcessor(t *testing.T) {
	const name = "test-capture-loadtest"
	exp := &captureExporter{}
	trace.RegisterSpanExporter(name, func(_ context.Context, _ trace.TraceConfig) (sdktrace.SpanExporter, error) {
		return exp, nil
	})

	b := traffic.DefaultBinding()
	b.Kind = func(context.Context) traffic.Kind { return traffic.KindLoadTest }

	gs.Configure(func(app gs.App) {
		app.Property("spring.observability.trace.exporter", name)
		app.Property("spring.observability.metrics.exporter", "none")
		app.Provide(func() traffic.Propagator {
			return traffic.NewDefaultPropagator(b)
		}).Name("test.propagator")
	}).RunTest(t, func(s *struct {
		Hook *loadTestHook `autowire:"otel.load-test-hook"`
	}) {
		assert.That(t, s.Hook).NotNil()
		tp, ok := otel.GetTracerProvider().(*sdktrace.TracerProvider)
		if !ok {
			t.Fatal("global TracerProvider must be the SDK provider")
		}
		_, span := tp.Tracer("test").Start(context.Background(), "op")
		span.End()
		assert.Error(t, tp.ForceFlush(context.Background())).Nil()

		spans := exp.collected()
		assert.Number(t, len(spans)).Equal(1)
		tagged := false
		for _, a := range spans[0].Attributes() {
			if a.Key == "load_test" && a.Value.AsBool() {
				tagged = true
			}
		}
		if !tagged {
			t.Fatal("a load-test span must carry load_test=true")
		}
	})
}
