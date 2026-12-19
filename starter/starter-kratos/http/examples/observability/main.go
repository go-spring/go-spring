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

// Command example instruments a kratos HTTP server with OpenTelemetry through
// kratos' native tracing and metrics middleware. The middleware is installed on
// the transport server inside the Server bean and runs through ctx.Middleware;
// the tracer provider and a manual metric reader are installed as OTel globals
// before the app starts, so the example runs offline. The app reads the span
// and the counter back and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/go-kratos/kratos/v2/middleware/metrics"
	"github.com/go-kratos/kratos/v2/middleware/tracing"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

const (
	addr      = "127.0.0.1:18231"
	greetPath = "/greet"
	reqCount  = "obs_http_requests_total"
)

var (
	spanExporter *tracetest.InMemoryExporter
	metricReader *sdkmetric.ManualReader
	requests     metric.Int64Counter
	seconds      metric.Float64Histogram
)

func init() {
	gs.Provide(func() *Observer { return &Observer{} })
	gs.Provide(func(o *Observer) StarterKratosHTTP.Server { return &apiServer{o} }).Name("api")
}

// apiServer mounts this example's routes and middleware on a server built by
// NewInstance.
type apiServer struct {
	o *Observer
}

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.HTTP.Use("/*",
		tracing.Server(),
		metrics.Server(metrics.WithRequests(requests), metrics.WithSeconds(seconds)),
	)
	s.HTTP.Route("/").GET(greetPath, func(c khttp.Context) error {
		// kratos HTTP middleware runs through the handler.
		_, err := c.Middleware(func(context.Context, any) (any, error) {
			d.o.calls++
			return nil, c.String(http.StatusOK, "pong")
		})(c, nil)
		return err
	})
	return s, nil
}

// Observer counts handler calls, proving the middleware chain reached the
// business handler.
type Observer struct{ calls int }

func main() {
	setup()
	smoke.Main(func() {
		runTest()
	}, "curl -i http://127.0.0.1:18231/greet")
}

// setup installs the OTel globals the kratos middleware reads: a tracer
// provider writing spans to memory and a meter provider with a manual reader.
func setup() {
	spanExporter = tracetest.NewInMemoryExporter()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spanExporter)))
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))

	metricReader = sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(metricReader))
	otel.SetMeterProvider(mp)

	meter := mp.Meter("go-spring.org/starter-kratos/http/examples/observability")
	var err error
	requests, err = meter.Int64Counter(reqCount, metric.WithUnit("{call}"))
	if err != nil {
		smoke.Fail("create counter: %v", err)
	}
	seconds, err = meter.Float64Histogram("obs_http_requests_seconds", metric.WithUnit("s"))
	if err != nil {
		smoke.Fail("create histogram: %v", err)
	}
}

func runTest() {
	const traceHex = "4bf92f3577b34da6a3ce929d0e0e4736"
	const spanHex = "00f067aa0ba902b7"

	smoke.WaitReady("http://"+addr, 8*time.Second)
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+greetPath, nil)
	req.Header.Set("traceparent", "00-"+traceHex+"-"+spanHex+"-01")
	smoke.Do(req).AssertStatus(http.StatusOK).AssertBody("pong")

	// The tracing middleware extracted the caller's trace id and created a
	// server span under it. kratos names an HTTP server span after the route.
	wantTrace, err := trace.TraceIDFromHex(traceHex)
	if err != nil {
		smoke.Fail("parse trace id: %v", err)
	}
	var found tracetest.SpanStub
	var ok bool
	for start := time.Now(); ; {
		for _, sp := range spanExporter.GetSpans() {
			if sp.Name == greetPath && sp.SpanContext.TraceID() == wantTrace {
				found, ok = sp, true
				break
			}
		}
		if ok || time.Since(start) > 5*time.Second {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ok {
		smoke.Fail("no server span named %s under trace %s; spans: %v", greetPath, traceHex, spanNames(spanExporter.GetSpans()))
	}
	fmt.Printf("trace: server span %s under caller trace %s\n", found.SpanContext.SpanID(), wantTrace)

	// The metrics middleware recorded the call into the counter.
	var rm metricdata.ResourceMetrics
	if err := metricReader.Collect(context.Background(), &rm); err != nil {
		smoke.Fail("collect metrics: %v", err)
	}
	n := sumCounter(rm, reqCount)
	if n < 1 {
		smoke.Fail("counter %s = %d, want at least 1", reqCount, n)
	}
	fmt.Printf("metrics: %s = %d\n", reqCount, n)

	fmt.Println("SMOKE OK")
}

func spanNames(spans tracetest.SpanStubs) []string {
	names := make([]string, 0, len(spans))
	for _, sp := range spans {
		names = append(names, sp.Name)
	}
	return names
}

// sumCounter sums every int64 data point of the named counter metric.
func sumCounter(rm metricdata.ResourceMetrics, name string) int64 {
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				for _, dp := range sum.DataPoints {
					total += dp.Value
				}
			}
		}
	}
	return total
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}
