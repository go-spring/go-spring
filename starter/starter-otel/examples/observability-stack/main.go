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

// Command app is the small emitter shared by every observability backend stack
// under this example. One startup emits one metric (Prometheus /metrics on
// :9090), one trace (OTLP/gRPC to 127.0.0.1:4317) and one structured JSON log
// line (./logs/app.log) carrying the same trace_id/span_id, then waits to be
// stopped. The stacks only change where those signals land, never how the app
// is wired.
package main

import (
	"context"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

var tag = log.RegisterBizTag("example", "")

// installLogCorrelation stamps every log record written with a span context
// with the active trace_id/span_id, so logs and traces correlate in every
// backend stack.
func installLogCorrelation() {
	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		sc := trace.SpanContextFromContext(ctx)
		if !sc.IsValid() {
			return nil
		}
		return []log.Field{
			log.String("trace_id", sc.TraceID().String()),
			log.String("span_id", sc.SpanID().String()),
		}
	}
}

func main() {
	installLogCorrelation()

	smoke.Run(func(ctx context.Context) {
		ctx, span := otel.Tracer("otel-stack-demo").Start(log.RootFields(), "otel-stack-demo-request")

		counter, err := otel.Meter("otel-stack-demo").Int64Counter("otel_stack_demo_operations")
		if err != nil {
			smoke.Fail("create counter: %v", err)
		}
		counter.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", "run")))

		log.Info(ctx, tag, "observability stack demo request", log.String("operation", "run"))
		span.End()

		<-ctx.Done()
	}, "curl http://127.0.0.1:9090/metrics")
}
