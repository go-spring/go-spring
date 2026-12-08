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

package StarterAnts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/panjf2000/ants/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestSubmitStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"ok", nil, statusOK},
		{"overload", ants.ErrPoolOverload, statusOverload},
		{"wrapped overload", fmt.Errorf("submit: %w", ants.ErrPoolOverload), statusOverload},
		{"closed", ants.ErrPoolClosed, statusClosed},
		{"wrapped closed", fmt.Errorf("submit: %w", ants.ErrPoolClosed), statusClosed},
		{"other error", errors.New("boom"), statusError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := submitStatus(tc.err); got != tc.want {
				t.Fatalf("submitStatus(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestOTelObserverEmitsSubmitCounterAndPoolGauges(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	prev := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	obs, err := NewOTelObserver()
	if err != nil {
		t.Fatalf("NewOTelObserver: %v", err)
	}

	rawIO, err := DefaultDriver{}.CreatePool(Config{Size: 1, Nonblocking: true})
	if err != nil {
		t.Fatalf("CreatePool io: %v", err)
	}
	rawCPU, err := DefaultDriver{}.CreatePool(Config{Size: 4})
	if err != nil {
		t.Fatalf("CreatePool cpu: %v", err)
	}

	ioPool := newObservedPool(rawIO, "io", nil, obs)
	cpuPool := newObservedPool(rawCPU, "cpu", nil, obs)
	defer cpuPool.Release()

	// Both pools must appear in the shared observable gauge.
	if got, want := gaugeInstances(t, reader, "ants.pool.cap"), []string{"cpu", "io"}; !slices.Equal(got, want) {
		t.Fatalf("ants.pool.cap instances = %v, want %v", got, want)
	}

	// Trigger ok + overload on ioPool.
	started := make(chan struct{})
	release := make(chan struct{})
	if err := ioPool.Submit(func() {
		close(started)
		<-release
	}); err != nil {
		t.Fatalf("Submit blocker: %v", err)
	}
	<-started
	if err := ioPool.Submit(func() {}); !errors.Is(err, ants.ErrPoolOverload) {
		t.Fatalf("Submit overload = %v, want ErrPoolOverload", err)
	}
	close(release)

	// Releasing ioPool unregisters its gauge callback and triggers closed on
	// subsequent Submit.
	ioPool.Release()
	if err := ioPool.Submit(func() {}); !errors.Is(err, ants.ErrPoolClosed) {
		t.Fatalf("Submit after release = %v, want ErrPoolClosed", err)
	}

	// Only cpu remains reported by the gauge after io is released.
	if got, want := gaugeInstances(t, reader, "ants.pool.cap"), []string{"cpu"}; !slices.Equal(got, want) {
		t.Fatalf("after releasing io, ants.pool.cap instances = %v, want %v", got, want)
	}

	got := submitTotals(t, reader)
	want := map[string]int64{
		"io.ok":       1,
		"io.overload": 1,
		"io.closed":   1,
	}
	if len(got) != len(want) {
		t.Fatalf("ants.submit.total = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("ants.submit.total[%q] = %d, want %d", k, got[k], v)
		}
	}
}

func TestInstrumentFailureReturnsError(t *testing.T) {
	prev := otel.GetMeterProvider()
	otel.SetMeterProvider(errMeterProvider{})
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	if _, err := NewOTelObserver(); !errors.Is(err, errInstrument) {
		t.Fatalf("NewOTelObserver() error = %v, want %v", err, errInstrument)
	}
}

type recordingObserver struct {
	mu          sync.Mutex
	submits     []string
	registered  []string
	unregCalled int
}

func (o *recordingObserver) Submit(instance, status string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.submits = append(o.submits, instance+":"+status)
}

func (o *recordingObserver) ObserveStats(instance string, _ func() Stats) (func(), error) {
	o.mu.Lock()
	o.registered = append(o.registered, instance)
	o.mu.Unlock()
	return func() {
		o.mu.Lock()
		o.unregCalled++
		o.mu.Unlock()
	}, nil
}

func TestObserverSeamAndIdempotentUnregister(t *testing.T) {
	raw, err := DefaultDriver{}.CreatePool(Config{Size: 2})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	obs := &recordingObserver{}
	pool := newObservedPool(raw, "jobs", nil, obs)

	done := make(chan struct{})
	if err := pool.Submit(func() { close(done) }); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	<-done

	// Release twice to confirm unregister runs once.
	pool.Release()
	pool.Release()

	if len(obs.registered) != 1 || obs.registered[0] != "jobs" {
		t.Fatalf("registered = %v, want [jobs]", obs.registered)
	}
	if obs.unregCalled != 1 {
		t.Fatalf("unregister called %d times, want 1", obs.unregCalled)
	}
	if len(obs.submits) != 1 || obs.submits[0] != "jobs:ok" {
		t.Fatalf("submits = %v, want [jobs:ok]", obs.submits)
	}
}

var errInstrument = errors.New("instrument refused")

type errMeter struct{ metric.Meter }

func (errMeter) Int64ObservableGauge(string, ...metric.Int64ObservableGaugeOption) (metric.Int64ObservableGauge, error) {
	return nil, errInstrument
}

type errMeterProvider struct{ metric.MeterProvider }

func (errMeterProvider) Meter(string, ...metric.MeterOption) metric.Meter { return errMeter{} }

func gaugeInstances(t *testing.T, r *sdkmetric.ManualReader, instrument string) []string {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	var names []string
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != instrument {
				continue
			}
			gauge, ok := m.Data.(metricdata.Gauge[int64])
			if !ok {
				t.Fatalf("%s: data is %T, want metricdata.Gauge[int64]", instrument, m.Data)
			}
			for _, dp := range gauge.DataPoints {
				if v, ok := dp.Attributes.Value(attribute.Key("instance")); ok {
					names = append(names, v.AsString())
				}
			}
		}
	}
	slices.Sort(names)
	return names
}

func submitTotals(t *testing.T, r *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "ants.submit.total" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				inst, status := "", ""
				for _, kv := range dp.Attributes.ToSlice() {
					switch kv.Key {
					case "instance":
						inst = kv.Value.AsString()
					case "status":
						status = kv.Value.AsString()
					}
				}
				out[inst+"."+status] += dp.Value
			}
		}
	}
	return out
}
