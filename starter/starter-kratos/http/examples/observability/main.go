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
	"time"

	"github.com/go-kratos/kratos/v2/middleware/metrics"
	"github.com/go-kratos/kratos/v2/middleware/tracing"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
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
	greetPath = "/greet"
	reqCount  = "obs_http_requests_total"
)

// otelHandles is what the example installs for the kratos middleware: the
// handles of the OTel globals, shared by the Server bean and the self-test.
type otelHandles struct {
	spanExporter *tracetest.InMemoryExporter
	metricReader *sdkmetric.ManualReader
	requests     metric.Int64Counter
	seconds      metric.Float64Histogram
}

// newOtelHandles installs the OTel globals the kratos middleware reads, which
// are a tracer provider writing spans to memory and a meter provider with a
// manual reader, and returns their handles.
func newOtelHandles() *otelHandles {
	h := &otelHandles{spanExporter: tracetest.NewInMemoryExporter(), metricReader: sdkmetric.NewManualReader()}
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(h.spanExporter)))
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(h.metricReader))
	otel.SetMeterProvider(mp)

	meter := mp.Meter("go-spring.org/starter-kratos/http/examples/observability")
	var err error
	h.requests, err = meter.Int64Counter(reqCount, metric.WithUnit("{call}"))
	if err != nil {
		smoke.Fail("create counter: %v", err)
	}
	h.seconds, err = meter.Float64Histogram("obs_http_requests_seconds", metric.WithUnit("s"))
	if err != nil {
		smoke.Fail("create histogram: %v", err)
	}
	return h
}

func init() {
	gs.Provide(newOtelHandles)
	gs.Provide(func(o *otelHandles) StarterKratosHTTP.Server { return &apiServer{o: o} }).Name("api")
}

// apiServer mounts this example's routes and middleware on a server built by
// NewInstance.
type apiServer struct {
	// o carries the handles of the OTel globals the middleware records into.
	o *otelHandles
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.HTTP.Use("/*",
		tracing.Server(),
		metrics.Server(metrics.WithRequests(d.o.requests), metrics.WithSeconds(d.o.seconds)),
	)
	s.HTTP.Route("/").GET(greetPath, func(c khttp.Context) error {
		// kratos HTTP middleware runs through the handler.
		_, err := c.Middleware(func(context.Context, any) (any, error) {
			return nil, c.String(http.StatusOK, "pong")
		})(c, nil)
		return err
	})
	return s, nil
}

func main() {
	smoke.Run(runTest)
}

// The parameter is what the self-test is given: the address the
// spring.kratos-http.api entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string       `value:"${spring.kratos-http.api.addr}"`
	Otel *otelHandles `autowire:""`
}) {
	const traceHex = "4bf92f3577b34da6a3ce929d0e0e4736"
	const spanHex = "00f067aa0ba902b7"

	req, _ := http.NewRequest(http.MethodGet, "http://"+ts.Addr+greetPath, nil)
	req.Header.Set("traceparent", "00-"+traceHex+"-"+spanHex+"-01")
	smoke.Do(req).AssertStatus(http.StatusOK).AssertBody("pong")

	// The tracing middleware extracted the caller's trace id and created a
	// server span under it. kratos names an HTTP server span after the route.
	wantTrace, err := trace.TraceIDFromHex(traceHex)
	if err != nil {
		smoke.Fail("parse trace id: %v", err)
	}
	var found tracetest.SpanStub
	smoke.Until(func() bool {
		var ok bool
		found, ok = telemetry.FindSpan(ts.Otel.spanExporter.GetSpans(), greetPath, wantTrace, trace.SpanKindUnspecified)
		return ok
	}, 5*time.Second, fmt.Sprintf("a server span named %s under trace %s; spans so far: %v", greetPath, traceHex, telemetry.SpanNames(ts.Otel.spanExporter.GetSpans())))
	fmt.Printf("trace: server span %s under caller trace %s\n", found.SpanContext.SpanID(), wantTrace)

	// The metrics middleware recorded the call into the counter.
	var rm metricdata.ResourceMetrics
	if err := ts.Otel.metricReader.Collect(ctx, &rm); err != nil {
		smoke.Fail("collect metrics: %v", err)
	}
	n := telemetry.SumCounter(rm, reqCount)
	if n < 1 {
		smoke.Fail("counter %s = %d, want at least 1", reqCount, n)
	}
	fmt.Printf("metrics: %s = %d\n", reqCount, n)

}
