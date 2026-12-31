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

// Package otlp registers the OTLP span exporters (otlp-grpc, otlp-http) with
// the trace span-exporter registry. It is registered by the top-level
// starter-otel package from its starter.go so the default exporter is available with no per-app
// wiring; an application that wants neither OTLP exporter can drop this import.
package otlp

import (
	"context"
	"time"

	"go-spring.org/starter-otel/internal/probe"
	"go-spring.org/starter-otel/trace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Register makes these exporters available under "otlp-grpc" and "otlp-http".
// Called from the starter's starter.go; the package declares no init of its own.
func Register() {
	trace.RegisterSpanExporter("otlp-grpc", newGRPC)
	trace.RegisterSpanExporter("otlp-http", newHTTP)
}

// newGRPC builds an OTLP/gRPC span exporter from the trace config. Endpoint is
// optional - empty falls back to the exporter's localhost:4317 default. The
// exporter connects lazily, so a startup probe WARNs once if the endpoint is
// not reachable (see internal/probe).
func newGRPC(ctx context.Context, cfg trace.TraceConfig) (sdktrace.SpanExporter, error) {
	opts := []otlptracegrpc.Option{}
	if cfg.Endpoint != "" {
		opts = append(opts, otlptracegrpc.WithEndpoint(cfg.Endpoint))
	}
	if cfg.Insecure {
		opts = append(opts, otlptracegrpc.WithInsecure())
	}
	probe.WarnOnce(ctx, "trace", orDefault(cfg.Endpoint, "localhost:4317"), 3*time.Second)
	return otlptracegrpc.New(ctx, opts...)
}

// newHTTP builds an OTLP/HTTP span exporter from the trace config. Endpoint is
// optional - empty falls back to the exporter's localhost:4318 default. The
// exporter connects lazily, so a startup probe WARNs once if the endpoint is
// not reachable (see internal/probe).
func newHTTP(ctx context.Context, cfg trace.TraceConfig) (sdktrace.SpanExporter, error) {
	opts := []otlptracehttp.Option{}
	if cfg.Endpoint != "" {
		opts = append(opts, otlptracehttp.WithEndpoint(cfg.Endpoint))
	}
	if cfg.Insecure {
		opts = append(opts, otlptracehttp.WithInsecure())
	}
	probe.WarnOnce(ctx, "trace", orDefault(cfg.Endpoint, "localhost:4318"), 3*time.Second)
	return otlptracehttp.New(ctx, opts...)
}

func orDefault(endpoint, def string) string {
	if endpoint == "" {
		return def
	}
	return endpoint
}
