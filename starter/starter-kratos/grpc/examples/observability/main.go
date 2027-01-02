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

// Command example instruments a kratos gRPC server with OpenTelemetry through
// kratos' native tracing and metrics middleware. The middleware is installed on
// the transport server inside the Server bean, the native code seam; a tracer
// provider and a manual metric reader are installed as OTel globals before the
// app starts, so the whole example runs offline. The app reads the span and the
// counter back and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/middleware/metrics"
	"github.com/go-kratos/kratos/v2/middleware/tracing"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"go-spring.org/starter-kratos/grpc/helloworld"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const reqCount = "obs_server_requests_total"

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

	meter := mp.Meter("go-spring.org/starter-kratos/grpc/examples/observability")
	var err error
	h.requests, err = meter.Int64Counter(reqCount, metric.WithUnit("{call}"))
	if err != nil {
		smoke.Fail("create counter: %v", err)
	}
	h.seconds, err = meter.Float64Histogram("obs_server_requests_seconds", metric.WithUnit("s"))
	if err != nil {
		smoke.Fail("create histogram: %v", err)
	}
	return h
}

func init() {
	gs.Provide(newOtelHandles)
	// Middleware is installed on the native transport server inside the
	// Server bean; kratos applies it to every method matching "/*".
	gs.Provide(func(o *otelHandles) StarterKratosGRPC.Server { return &apiServer{o: o} }).Name("api")
}

// apiServer registers this example's services and middleware on a server built
// by NewInstance.
type apiServer struct {
	// o carries the handles of the OTel globals the middleware records into.
	o *otelHandles
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.GRPC.Use("/*",
		tracing.Server(),
		metrics.Server(metrics.WithRequests(d.o.requests), metrics.WithSeconds(d.o.seconds)),
	)
	helloworld.Register(s.GRPC, echoImpl{})
	return s, nil
}

type echoImpl struct{}

func (echoImpl) Greet(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String("pong"), nil
}

func main() {
	smoke.Run(runTest)
}

// The parameter is what the self-test is given: the address the
// spring.kratos-grpc.api entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string       `value:"${spring.kratos-grpc.api.addr}"`
	Otel *otelHandles `autowire:""`
}) {
	const traceHex = "4bf92f3577b34da6a3ce929d0e0e4736"
	const spanHex = "00f067aa0ba902b7"

	conn, err := grpc.NewClient(ts.Addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", ts.Addr, err)
	}
	defer conn.Close()

	var resp *wrapperspb.StringValue
	smoke.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ctx = metadata.AppendToOutgoingContext(ctx, "traceparent", "00-"+traceHex+"-"+spanHex+"-01")
		var err error
		resp, err = helloworld.Greet(ctx, conn, "x", nil)
		cancel()
		return err
	}, 8*time.Second, "call "+helloworld.Method)
	if resp.GetValue() != "pong" {
		smoke.Fail("reply: got %q want pong", resp.GetValue())
	}

	// The tracing middleware extracted the caller's trace id and created a
	// server span under it.
	wantTrace, err := trace.TraceIDFromHex(traceHex)
	if err != nil {
		smoke.Fail("parse trace id: %v", err)
	}
	var found tracetest.SpanStub
	smoke.Until(func() bool {
		var ok bool
		found, ok = telemetry.FindSpan(ts.Otel.spanExporter.GetSpans(), helloworld.Method, wantTrace, trace.SpanKindUnspecified)
		return ok
	}, 5*time.Second, fmt.Sprintf("a server span named %s under trace %s; spans so far: %v", helloworld.Method, traceHex, telemetry.SpanNames(ts.Otel.spanExporter.GetSpans())))
	fmt.Printf("trace: server span %s under caller trace %s\n", found.SpanContext.SpanID(), wantTrace)

	// The metrics middleware recorded the call into the counter the example
	// registered on the manual reader.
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
