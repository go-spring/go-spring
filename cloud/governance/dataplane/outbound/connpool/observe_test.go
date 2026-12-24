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

package connpool

import (
	"context"
	"testing"

	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// otelHarness routes the package's instruments into a manual reader so a test
// can pull a collection on demand.
type otelHarness struct {
	reader *sdkmetric.ManualReader
	prev   metric.MeterProvider
}

func newOtelHarness(t *testing.T) *otelHarness {
	t.Helper()
	h := &otelHarness{reader: sdkmetric.NewManualReader()}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(h.reader))
	h.prev = otel.GetMeterProvider()
	otel.SetMeterProvider(mp)
	t.Cleanup(func() {
		otel.SetMeterProvider(h.prev)
		_ = mp.Shutdown(context.Background())
	})
	return h
}

// collect pulls one collection and returns every connpool data point as
// "metric attrs": value. Two callbacks writing the same key would add up
// for the counter, so a doubled value is what a missing replace looks like.
func (h *otelHarness) collect(t *testing.T) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	assert.That(t, h.reader.Collect(context.Background(), &rm)).Nil()
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		if sm.Scope.Name != componentName {
			continue
		}
		for _, m := range sm.Metrics {
			key := func(p metricdata.DataPoint[int64]) string {
				return m.Name + " " + p.Attributes.Encoded(attribute.DefaultEncoder())
			}
			switch d := m.Data.(type) {
			case metricdata.Gauge[int64]:
				for _, p := range d.DataPoints {
					out[key(p)] = p.Value
				}
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					out[key(p)] = p.Value
				}
			}
		}
	}
	return out
}

func TestObserver_RegisterAndPreStop(t *testing.T) {
	h := newOtelHarness(t)
	obs, err := NewOTelObserver()
	assert.That(t, err).Nil()

	obs.RegisterPool("cache", func() PoolStats { return PoolStats{Hit: 100, Idle: 3, MaxActive: 10} })
	obs.RegisterPool("cache", func() PoolStats { return PoolStats{Hit: 7, Idle: 1, MaxActive: 10} })
	obs.RegisterPool("queue", func() PoolStats { return PoolStats{Hit: 50, Idle: 0, MaxActive: 4} })

	// A re-registration under the same name replaces the first one: the
	// counter reads the second registration's value, not the sum of both.
	got := h.collect(t)
	assert.That(t, got["connpool.acquire.total outcome=hit,pool=cache"]).Equal(int64(7))
	assert.That(t, got["connpool.conn.idle pool=cache"]).Equal(int64(1))
	assert.That(t, got["connpool.acquire.total outcome=hit,pool=queue"]).Equal(int64(50))
	assert.That(t, got["connpool.conn.limit kind=active,pool=queue"]).Equal(int64(4))

	// PreStop ends every registration; a second call is a no-op.
	obs.(*otelObserver).PreStop(context.Background())
	assert.That(t, len(h.collect(t))).Equal(0)
	obs.(*otelObserver).PreStop(context.Background())
	assert.That(t, len(h.collect(t))).Equal(0)
}
