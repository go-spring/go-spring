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

// Package smoke holds the small observability self-assertions shared by
// starter examples. It is example-only glue — never imported by starters or
// application code — so thirty-odd examples do not each carry a copy of the
// Prometheus scrape poll and Jaeger trace lookup.
// Package telemetry is the observability half of a smoke test: it checks the
// metrics an example exposes and the traces it emitted, either through the
// OpenTelemetry SDK's in-memory exporters or through a Jaeger query endpoint.
//
// Verify is the standard check the non-server examples run; the rest are for
// examples that assert on specific series or spans.
package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"go-spring.org/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// DefaultJaegerURL is the local Jaeger query endpoint mapped by every
// example's docker-compose.yml under the "otel" profile.
const DefaultJaegerURL = "http://127.0.0.1:16686"

// Verify runs the standard example observability check:
//   - always scrapes metricsURL (e.g. actuator :9370/metrics) for marker;
//   - when the "otel" profile is active (GS_SPRING_PROFILES_ACTIVE contains
//     "otel"), flushes the process TracerProvider and asserts at least one
//     trace for service reached Jaeger at DefaultJaegerURL.
func Verify(metricsURL, marker, service string) error {
	if err := AssertMetrics(metricsURL, marker); err != nil {
		return err
	}
	fmt.Printf("observability: metrics (%s) exposed on %s\n", marker, metricsURL)
	if !OTelProfileActive() {
		return nil
	}
	if err := AssertJaegerTraces(service); err != nil {
		return err
	}
	fmt.Printf("observability: traces found in Jaeger for service %q\n", service)
	return nil
}

// OTelProfileActive reports whether GS_SPRING_PROFILES_ACTIVE enables the
// "otel" profile (supports comma-separated profile lists such as "dev,otel").
func OTelProfileActive() bool {
	for p := range strings.SplitSeq(os.Getenv("GS_SPRING_PROFILES_ACTIVE"), ",") {
		if strings.TrimSpace(p) == "otel" {
			return true
		}
	}
	return false
}

// AssertMetrics polls metricsURL until it responds 200 with a body containing
// marker (the actuator binds asynchronously), failing after ~5s.
func AssertMetrics(metricsURL, marker string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	var lastErr error
	for range 50 {
		resp, err := client.Get(metricsURL)
		if err == nil {
			b, rerr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if rerr == nil && resp.StatusCode == http.StatusOK && strings.Contains(string(b), marker) {
				return nil
			}
			lastErr = fmt.Errorf("status=%d err=%v (marker %q not found)", resp.StatusCode, rerr, marker)
		} else {
			lastErr = err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("smoke: %s did not expose %q: %w", metricsURL, marker, lastErr)
}

// AssertJaegerTraces flushes the global TracerProvider and checks DefaultJaegerURL
// for at least one trace belonging to service.
func AssertJaegerTraces(service string) error {
	return AssertJaegerTracesAt(DefaultJaegerURL, service)
}

// AssertJaegerTracesAt is AssertJaegerTraces against an explicit Jaeger base URL.
func AssertJaegerTracesAt(jaegerURL, service string) error {
	if flusher, ok := otel.GetTracerProvider().(interface{ ForceFlush(context.Context) error }); ok {
		ctx, cancel := context.WithTimeout(log.RootFields(), 5*time.Second)
		err := flusher.ForceFlush(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("smoke: trace flush: %w", err)
		}
	}

	endpoint := strings.TrimRight(jaegerURL, "/") + "/api/traces?service=" + url.QueryEscape(service) + "&limit=1"
	client := &http.Client{Timeout: 2 * time.Second}
	var lastErr error
	for range 25 {
		resp, err := client.Get(endpoint)
		if err == nil {
			b, rerr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if rerr == nil && resp.StatusCode == http.StatusOK {
				var payload struct {
					Data []json.RawMessage `json:"data"`
				}
				if jerr := json.Unmarshal(b, &payload); jerr == nil && len(payload.Data) > 0 {
					return nil
				}
				lastErr = fmt.Errorf("empty trace list for service %q", service)
			} else {
				lastErr = fmt.Errorf("status=%d err=%v", resp.StatusCode, rerr)
			}
		} else {
			lastErr = err
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("smoke: no traces found in Jaeger at %s for service %q: %w", jaegerURL, service, lastErr)
}

// SumCounter sums every data point of the Sum metric named name, over every
// scope — a request counter the SDK exported into memory, for instance.
func SumCounter(rm metricdata.ResourceMetrics, name string) int64 {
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

// SpanNames lists the names of the spans an in-memory exporter holds, in
// order, for a failure message.
func SpanNames(spans tracetest.SpanStubs) []string {
	var names []string
	for _, sp := range spans {
		names = append(names, sp.Name)
	}
	return names
}

// FindSpan returns the first span named name with the given kind and trace
// id; a zero traceID or kind matches any. A name of "" matches any name.
func FindSpan(spans tracetest.SpanStubs, name string, traceID trace.TraceID, kind trace.SpanKind) (tracetest.SpanStub, bool) {
	for _, sp := range spans {
		if name != "" && sp.Name != name {
			continue
		}
		if kind != trace.SpanKindUnspecified && sp.SpanKind != kind {
			continue
		}
		if traceID != (trace.TraceID{}) && sp.SpanContext.TraceID() != traceID {
			continue
		}
		return sp, true
	}
	return tracetest.SpanStub{}, false
}
