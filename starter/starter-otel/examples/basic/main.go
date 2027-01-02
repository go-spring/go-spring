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

// Command example is the consolidated observability smoke: it imports
// starter-otel (Prometheus metrics exporter) alongside starter-actuator and
// proves the two observability outcomes end to end, with no per-component wiring:
//
//  1. /metrics is served on the actuator's single management port (:9370),
//     not a separate metrics port - starter-otel contributes its Prometheus
//     scrape handler as an endpoint.Endpoint and the actuator mounts it.
//  2. A log line written inside a span carries that span's trace_id/span_id,
//     so a log can be correlated with its trace - starter-otel installs the
//     canonical log.FieldsFromContext hook by default.
package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/log"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/otel"
)

// tag routes the demo log line as a business log so it is easy to spot in the
// smoke output.
var tag = log.RegisterBizTag("example", "")

// tagSlog routes standard-library slog records (third-party libraries) into
// the same log pipeline, under their own tag.
var tagSlog = log.RegisterAppTag("slog", "")

func main() {
	// Make this package the backend for the standard slog track: libraries
	// logging through slog now join the same pipeline and context fields.
	slog.SetDefault(slog.New(log.SlogHandler(tagSlog)))

	smoke.Run(runTest)
}

// runTest exercises both observability outcomes and exits non-zero on any
// failure, then triggers a graceful shutdown.
//
// The parameter is what the self-test is given: the actuator's address, where
// /metrics is mounted alongside the actuator's own endpoints.
func runTest(ctx context.Context, ts *struct {
	ActuatorAddr string `value:"${spring.actuator.addr}"`
}) {
	// (1) Trace ↔ log correlation. Start a span, then confirm starter-otel's
	// default log hook lifts the span's trace_id/span_id off the context.
	// Emitting a real log line proves the same ids render in the log output.
	ctx, span := otel.Tracer("example").Start(ctx, "demo-request")
	log.Info(ctx, tag, "handling demo request")

	fields := log.FieldsFromContext(ctx)
	traceID := span.SpanContext().TraceID().String()
	spanID := span.SpanContext().SpanID().String()

	// A third-party library logging through the standard slog track lands in
	// the same pipeline and carries the same trace_id: the handler routes the
	// record through log's context hooks, exactly like a framework line.
	var slogBuf bytes.Buffer
	oldStdout := log.Stdout
	log.Stdout = &slogBuf
	slog.InfoContext(ctx, "third-party slog line")
	log.Stdout = oldStdout
	if !strings.Contains(slogBuf.String(), "trace_id="+traceID) {
		smoke.Fail("slog log line missing trace_id=%s: %s", traceID, slogBuf.String())
	}
	fmt.Printf("slog correlation OK: trace_id=%s\n", traceID)

	span.End()

	if !hasKey(fields, "trace_id") || !hasKey(fields, "span_id") {
		smoke.Fail("trace correlation missing: FieldsFromContext=%v", fields)
	}
	if !span.SpanContext().IsValid() {
		smoke.Fail("span context is not valid; tracing not active")
	}
	fmt.Printf("log correlation OK: trace_id=%s span_id=%s\n", traceID, spanID)

	// (2) Prometheus /metrics on the actuator management port. metrics.port=0 in
	// the config disables the dedicated scrape server, so this endpoint proves
	// the actuator is serving otel's metrics - a single management port.
	base := "http://" + ts.ActuatorAddr
	if err := telemetry.AssertMetrics(base+"/metrics", "go_goroutine_count"); err != nil {
		smoke.Fail("actuator /metrics: %v", err)
	}
	fmt.Println("actuator /metrics OK: runtime metrics exposed on", base)

	// The actuator's own endpoints still work alongside the mounted /metrics.
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	fmt.Println("actuator /health OK")

}

// hasKey reports whether fields contains a field with the given key.
func hasKey(fields []log.Field, key string) bool {
	for _, f := range fields {
		if f.Key == key {
			return true
		}
	}
	return false
}
