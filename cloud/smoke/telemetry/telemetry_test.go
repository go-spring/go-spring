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

package telemetry

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestOtelProfileActive(t *testing.T) {
	t.Setenv("GS_SPRING_PROFILES_ACTIVE", "")
	if otelProfileActive() {
		t.Fatal("expected inactive when empty")
	}
	t.Setenv("GS_SPRING_PROFILES_ACTIVE", "dev, otel")
	if !otelProfileActive() {
		t.Fatal("expected active in comma-separated list")
	}
	t.Setenv("GS_SPRING_PROFILES_ACTIVE", "dev")
	if otelProfileActive() {
		t.Fatal("expected inactive for other profile")
	}
}

func TestAssertMetrics(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("go_goroutine_count 12\n"))
	}))
	defer srv.Close()

	if err := AssertMetrics(srv.URL, "go_goroutine_count"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAssertJaegerTracesAt(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("service") != "demo-svc" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// First hit returns an empty data array — must NOT pass (fixes the old
		// strings.Contains(`"data":[`) false-positive bug).
		if hits.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"traceID":"abc"}]}`))
	}))
	defer srv.Close()

	if err := assertJaegerTracesAt(srv.URL, "demo-svc"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hits.Load() < 2 {
		t.Fatalf("expected empty data array to trigger retry, hits=%d", hits.Load())
	}
}

func TestSumCounterAndSpans(t *testing.T) {
	rm := metricdata.ResourceMetrics{}
	scope := metricdata.ScopeMetrics{Metrics: []metricdata.Metrics{
		{Name: "http_server_request_count", Data: metricdata.Sum[int64]{DataPoints: []metricdata.DataPoint[int64]{{Value: 2}, {Value: 3}}}},
		{Name: "other", Data: metricdata.Sum[int64]{DataPoints: []metricdata.DataPoint[int64]{{Value: 100}}}},
	}}
	rm.ScopeMetrics = []metricdata.ScopeMetrics{scope, scope}
	assert.That(t, SumCounter(rm, "http_server_request_count")).Equal(int64(10))
	assert.That(t, SumCounter(rm, "missing")).Equal(int64(0))

	id := trace.TraceID{1}
	other := trace.TraceID{2}
	spans := tracetest.SpanStubs{
		{Name: "GET /hello", SpanContext: trace.NewSpanContext(trace.SpanContextConfig{TraceID: id}), SpanKind: trace.SpanKindServer},
		{Name: "GET /hello", SpanContext: trace.NewSpanContext(trace.SpanContextConfig{TraceID: other}), SpanKind: trace.SpanKindClient},
	}
	assert.That(t, SpanNames(spans)).Equal([]string{"GET /hello", "GET /hello"})
	sp, ok := FindSpan(spans, "GET /hello", id, trace.SpanKindServer)
	assert.That(t, ok).True()
	assert.That(t, sp.SpanContext.TraceID()).Equal(id)
	_, ok = FindSpan(spans, "GET /hello", id, trace.SpanKindClient)
	assert.That(t, ok).False()
	_, ok = FindSpan(spans, "GET /missing", trace.TraceID{}, trace.SpanKindUnspecified)
	assert.That(t, ok).False()
	_, ok = FindSpan(spans, "", other, trace.SpanKindUnspecified)
	assert.That(t, ok).True()
}
