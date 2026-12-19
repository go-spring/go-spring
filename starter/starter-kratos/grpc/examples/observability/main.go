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
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/go-kratos/kratos/v2/middleware/metrics"
	"github.com/go-kratos/kratos/v2/middleware/tracing"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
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

const (
	addr     = "127.0.0.1:18131"
	method   = "/obs.Echo/Echo"
	reqCount = "obs_server_requests_total"
)

var (
	spanExporter *tracetest.InMemoryExporter
	metricReader *sdkmetric.ManualReader
	requests     metric.Int64Counter
	seconds      metric.Float64Histogram
)

func init() {
	gs.Provide(func() *Observer { return &Observer{} })

	// Middleware is installed on the native transport server inside the
	// Server bean; kratos applies it to every method matching "/*".
	gs.Provide(func(o *Observer) StarterKratosGRPC.Server { return &apiServer{o} }).Name("api")
}

// apiServer registers this example's services and middleware on a server built
// by NewInstance.
type apiServer struct {
	o *Observer
}

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosGRPC.Config, _ *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	s, err := StarterKratosGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.GRPC.Use("/*",
		tracing.Server(),
		metrics.Server(metrics.WithRequests(requests), metrics.WithSeconds(seconds)),
	)
	s.GRPC.RegisterService(&echoDesc, echoImpl{observer: d.o})
	return s, nil
}

// Observer counts handler calls, proving the middleware chain reached the
// business handler.
type Observer struct{ calls int }

type echoImpl struct{ observer *Observer }

func (e echoImpl) Echo(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	e.observer.calls++
	return wrapperspb.String("pong"), nil
}

type echoServer interface {
	Echo(context.Context, *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

var echoDesc = grpc.ServiceDesc{
	ServiceName: "obs.Echo",
	HandlerType: (*echoServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Echo",
		Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			in := new(wrapperspb.StringValue)
			if err := dec(in); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return srv.(echoServer).Echo(ctx, in)
			}
			info := &grpc.UnaryServerInfo{Server: srv, FullMethod: method}
			handler := func(ctx context.Context, req any) (any, error) {
				return srv.(echoServer).Echo(ctx, req.(*wrapperspb.StringValue))
			}
			return interceptor(ctx, in, info, handler)
		},
	}},
	Metadata: "obs.proto",
}

func main() {
	setup()
	smoke.Main(func() {
		runTest()
	}, "grpcurl -plaintext -d '{\"value\":\"x\"}' 127.0.0.1:18131 obs.Echo/Echo")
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

	meter := mp.Meter("go-spring.org/starter-kratos/grpc/examples/observability")
	var err error
	requests, err = meter.Int64Counter(reqCount, metric.WithUnit("{call}"))
	if err != nil {
		smoke.Fail("create counter: %v", err)
	}
	seconds, err = meter.Float64Histogram("obs_server_requests_seconds", metric.WithUnit("s"))
	if err != nil {
		smoke.Fail("create histogram: %v", err)
	}
}

func runTest() {
	const traceHex = "4bf92f3577b34da6a3ce929d0e0e4736"
	const spanHex = "00f067aa0ba902b7"

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial %s: %v", addr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ctx = metadata.AppendToOutgoingContext(ctx, "traceparent", "00-"+traceHex+"-"+spanHex+"-01")
		err = conn.Invoke(ctx, method, wrapperspb.String("x"), resp)
		cancel()
		if err == nil || time.Since(start) > 8*time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		smoke.Fail("call: %v", err)
	}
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
	var ok bool
	for start := time.Now(); ; {
		for _, sp := range spanExporter.GetSpans() {
			if sp.Name == method && sp.SpanContext.TraceID() == wantTrace {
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
		smoke.Fail("no server span named %s under trace %s; spans: %v", method, traceHex, spanNames(spanExporter.GetSpans()))
	}
	fmt.Printf("trace: server span %s under caller trace %s\n", found.SpanContext.SpanID(), wantTrace)

	// The metrics middleware recorded the call into the counter the example
	// registered on the manual reader.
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
