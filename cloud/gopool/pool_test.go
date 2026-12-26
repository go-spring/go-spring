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

package gopool

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"go-spring.org/stdlib/goutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// fakeTerminal is the backend seam fake. Submit pops the next scripted outcome
// and runs the task synchronously when it is nil; once released, Submit fails
// with ErrPoolClosed. Stats returns cap plus fixed values.
type fakeTerminal struct {
	errs     []error
	cap      int
	released bool
}

func (t *fakeTerminal) Submit(task func()) error {
	if t.released {
		return ErrPoolClosed
	}
	if len(t.errs) > 0 {
		err := t.errs[0]
		t.errs = t.errs[1:]
		if err != nil {
			return err
		}
	}
	task()
	return nil
}

func (t *fakeTerminal) Stats() Stats {
	return Stats{Cap: t.cap, Running: 1, Free: 2, Waiting: 3}
}

func (t *fakeTerminal) Release() { t.released = true }

type recordingObserver struct {
	mu         sync.Mutex
	submits    []string
	registered []string
	stats      []Stats
}

func (o *recordingObserver) Submit(_ context.Context, instance, status string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.submits = append(o.submits, instance+":"+status)
}

func (o *recordingObserver) ObserveStats(instance string, read func() Stats) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.registered = append(o.registered, instance)
	o.stats = append(o.stats, read())
	return nil
}

func TestSubmitStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"ok", nil, statusOK},
		{"overload", ErrPoolOverload, statusOverload},
		{"wrapped overload", errors.Join(errors.New("submit"), ErrPoolOverload), statusOverload},
		{"closed", ErrPoolClosed, statusClosed},
		{"wrapped closed", errors.Join(errors.New("submit"), ErrPoolClosed), statusClosed},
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
	ioRaw := &fakeTerminal{cap: 1}
	// A pool registers its gauges and reports outcomes through the Observer;
	// the pool releases nothing, the observer's PreStop ends every series.
	if err := obs.ObserveStats("cpu", (&fakeTerminal{cap: 4}).Stats); err != nil {
		t.Fatalf("ObserveStats(cpu): %v", err)
	}
	if err := obs.ObserveStats("io", ioRaw.Stats); err != nil {
		t.Fatalf("ObserveStats(io): %v", err)
	}
	// A registration under a name already present replaces the previous one.
	if err := obs.ObserveStats("cpu", (&fakeTerminal{cap: 8}).Stats); err != nil {
		t.Fatalf("ObserveStats(cpu) again: %v", err)
	}
	if n := len(obs.regs); n != 2 {
		t.Fatalf("registrations after re-registering cpu = %d, want 2", n)
	}

	// Both pools must appear in the shared observable gauge.
	if got, want := gaugeInstances(t, reader, "ants.pool.cap"), []string{"cpu", "io"}; !slices.Equal(got, want) {
		t.Fatalf("ants.pool.cap instances = %v, want %v", got, want)
	}

	// One ok, one overload, then closed after release on io.
	for _, err := range []error{nil, ErrPoolOverload, ErrPoolClosed} {
		obs.Submit(context.Background(), "io", submitStatus(err))
	}
	// PreStop ends every series at once; a second call is a no-op.
	obs.PreStop(context.Background())
	if got := gaugeInstances(t, reader, "ants.pool.cap"); len(got) != 0 {
		t.Fatalf("after PreStop, ants.pool.cap instances = %v, want none", got)
	}
	obs.PreStop(context.Background())
	if got := gaugeInstances(t, reader, "ants.pool.cap"); len(got) != 0 {
		t.Fatalf("after a second PreStop, ants.pool.cap instances = %v, want none", got)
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

var errInstrument = errors.New("instrument refused")

type errMeter struct{ metric.Meter }

func (errMeter) Int64ObservableGauge(string, ...metric.Int64ObservableGaugeOption) (metric.Int64ObservableGauge, error) {
	return nil, errInstrument
}

type errMeterProvider struct{ metric.MeterProvider }

func (errMeterProvider) Meter(string, ...metric.MeterOption) metric.Meter { return errMeter{} }

func TestInstrumentFailureReturnsError(t *testing.T) {
	prev := otel.GetMeterProvider()
	otel.SetMeterProvider(errMeterProvider{})
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	if _, err := NewOTelObserver(); !errors.Is(err, errInstrument) {
		t.Fatalf("NewOTelObserver() error = %v, want %v", err, errInstrument)
	}
}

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

func newTestPool(t *testing.T, name string, term Terminal, obs Observer) *Pool {
	t.Helper()
	p, err := NewPool(name, term, obs)
	if err != nil {
		t.Fatalf("NewPool(%q): %v", name, err)
	}
	return p
}

// A pool reports every submit outcome under its name and registers its stats
// gauges at construction, not at the first submit: a pool that is never
// submitted to is still visible.
func TestPoolReportsThroughObserver(t *testing.T) {
	obs := &recordingObserver{}
	// The terminal accepts the first task and rejects the second as overloaded.
	term := &fakeTerminal{cap: 4, errs: []error{nil, ErrPoolOverload}}
	pool := newTestPool(t, "io", term, obs)

	if len(obs.registered) != 1 || obs.registered[0] != "io" {
		t.Fatalf("registered = %v, want [io]", obs.registered)
	}
	if got := pool.Stats(); got != term.Stats() {
		t.Fatalf("Stats() = %+v, want the terminal's %+v", got, term.Stats())
	}

	for _, want := range []error{nil, ErrPoolOverload} {
		if _, err := pool.Submit(t.Context(), func(context.Context) {}, goutil.InheritCancel); !errors.Is(err, want) {
			t.Fatalf("Submit = %v, want %v", err, want)
		}
	}
	pool.Release()
	if _, err := pool.Submit(t.Context(), func(context.Context) {}, goutil.InheritCancel); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("Submit after release = %v, want ErrPoolClosed", err)
	}

	want := []string{"io:ok", "io:overload", "io:closed"}
	if !slices.Equal(obs.submits, want) {
		t.Fatalf("submits = %v, want %v", obs.submits, want)
	}
	if !term.released {
		t.Fatal("Release did not release the terminal")
	}
}

// A nil Observer is the single "off" switch: nothing is registered and
// nothing is reported.
func TestPoolWithoutObserver(t *testing.T) {
	pool := newTestPool(t, "io", &fakeTerminal{}, nil)
	if _, err := pool.Submit(t.Context(), func(context.Context) {}, goutil.InheritCancel); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	pool.Release()
}

type failingObserver struct{ err error }

func (o failingObserver) Submit(context.Context, string, string) {}

func (o failingObserver) ObserveStats(string, func() Stats) error { return o.err }

// A registration failure fails construction, and the terminal the pool was
// handed is released: a pool that was never built owns nothing.
func TestNewPoolFailsAtConstruction(t *testing.T) {
	if _, err := NewPool("io", nil, nil); err == nil {
		t.Fatal("NewPool(nil terminal) = nil error, want an error")
	}

	refused := errors.New("refused")
	term := &fakeTerminal{}
	_, err := NewPool("io", term, failingObserver{err: refused})
	if !errors.Is(err, refused) {
		t.Fatalf("NewPool error = %v, want %v", err, refused)
	}
	if !term.released {
		t.Fatal("a pool that failed construction did not release its terminal")
	}
}

func TestSubmitValueReturnsTaskOutcome(t *testing.T) {
	ctx := t.Context()
	pool := newTestPool(t, "io", &fakeTerminal{}, nil)

	s, err := pool.SubmitValue(ctx, func(ctx context.Context) (int, error) { return 7, nil }, goutil.InheritCancel)
	if err != nil {
		t.Fatalf("SubmitValue: %v", err)
	}
	if v, err := s.Wait(); v != 7 || err != nil {
		t.Fatalf("Wait = (%d, %v), want (7, nil)", v, err)
	}

	// A rejected submit yields no handle; the caller keeps the error.
	busy := newTestPool(t, "io", &fakeTerminal{errs: []error{ErrPoolOverload}}, nil)
	if s, err := busy.SubmitValue(ctx, func(context.Context) (int, error) { return 0, nil }, goutil.InheritCancel); !errors.Is(err, ErrPoolOverload) || s != nil {
		t.Fatalf("SubmitValue = (%v, %v), want nil handle and ErrPoolOverload", s, err)
	}

	// A panic inside f is reported and surfaces as Wait's error.
	prev := goutil.OnPanic
	goutil.OnPanic = func(context.Context, goutil.PanicInfo) {}
	t.Cleanup(func() { goutil.OnPanic = prev })
	s, err = pool.SubmitValue(ctx, func(context.Context) (int, error) { panic("boom") }, goutil.InheritCancel)
	if err != nil {
		t.Fatalf("SubmitValue: %v", err)
	}
	if v, err := s.Wait(); v != 0 || err == nil {
		t.Fatalf("Wait = (%d, %v), want zero value and a panic error", v, err)
	}
}

func TestSubmitDetachesContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	pool := newTestPool(t, "io", &fakeTerminal{}, nil)
	s, err := pool.Submit(ctx, func(ctx context.Context) {
		if ctx.Err() != nil {
			t.Error("detached task saw the parent cancellation")
		}
	}, goutil.DetachCancel)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	cancel()
	s.Wait()
}
