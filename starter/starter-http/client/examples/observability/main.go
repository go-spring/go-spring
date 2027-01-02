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

// Package main is starter-http/client's observability example: the client's
// otelhttp transport injects a W3C traceparent header (observed echoed by the
// backend), and starter-actuator + starter-otel expose health probes and
// runtime metrics with no application-side instrumentation.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	_ "go-spring.org/starter-http/client"
	"go-spring.org/starter-http/client/examples/basic/proto"
	"go-spring.org/stdlib/goutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

const addrBackend = "127.0.0.1:9484"

func main() {
	// Install a real tracer provider and the W3C propagator so the starter's
	// otelhttp layer produces a valid client span and injects a traceparent
	// header. Without this the global tracer is a no-op and nothing propagates.
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample())))
	otel.SetTextMapPropagator(propagation.TraceContext{})

	mux := http.NewServeMux()
	mux.HandleFunc("/greet", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w,
			`{"message":"Hello, %s!","servedBy":"backend","traceParent":%q}`,
			r.URL.Query().Get("name"), r.Header.Get("traceparent"))
	})
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		_ = http.ListenAndServe(addrBackend, mux)
	}, goutil.InheritCancel)

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	ActuatorAddr string `value:"${spring.actuator.addr}"`
}) {
	client := &proto.Client{Target: addrBackend}

	spanCtx, span := otel.Tracer("example").Start(ctx, "greet-call")
	traceID := span.SpanContext().TraceID().String()
	_, out, err := client.Greet(spanCtx, &proto.GreetReq{Name: "Alan"})
	span.End()
	if err != nil {
		smoke.Fail("traced call failed: %v", err)
	}
	if out.Message != "Hello, Alan!" || out.ServedBy != "backend" {
		smoke.Fail("unexpected response: %+v", out)
	}
	if out.TraceParent == "" || !strings.Contains(out.TraceParent, traceID) {
		smoke.Fail("trace not propagated: traceparent=%q want trace_id=%s", out.TraceParent, traceID)
	}
	fmt.Printf("trace propagation OK: trace_id=%s echoed as %q\n", traceID, out.TraceParent)
	verifyObservability("http://" + ts.ActuatorAddr)
}
