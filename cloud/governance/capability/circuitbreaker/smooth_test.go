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

// Internal tests so the admission coin can be pinned: with a deterministic
// draw, a progressive breaker's probe/ramp paths are exercised without relying
// on randomness.

package circuitbreaker

import (
	"testing"
	"time"
)

func newSmooth(t *testing.T, spec Spec) *Breaker {
	t.Helper()
	spec.Strategy = StrategySmoothErrorRate
	b, err := New(spec)
	if err != nil {
		t.Fatalf("New(smooth) = %v", err)
	}
	b.randFloat = func() float64 { return 0 } // always admit the probe / ramp call
	return b
}

func smoothSpec() Spec {
	return Spec{
		Strategy:        StrategySmoothErrorRate,
		FailureRate:     0.5,
		MinSamples:      2,
		Window:          time.Minute,
		OpenDuration:    time.Hour, // never recover by cool-down in these tests
		ProbeRatio:      0.1,
		RecoverDuration: 10 * time.Millisecond,
	}
}

func TestSmoothRequiresRecoveryKnobs(t *testing.T) {
	base := Spec{Strategy: StrategySmoothErrorRate, FailureRate: 0.5, MinSamples: 2, Window: time.Minute}
	if _, err := New(base); err == nil {
		t.Fatal("want an error without probe ratio / recover duration")
	}
	base.ProbeRatio = 0.1
	if _, err := New(base); err == nil {
		t.Fatal("want an error without a recover duration")
	}
	base.RecoverDuration = time.Second
	if _, err := New(base); err != nil {
		t.Fatalf("valid smooth spec rejected: %v", err)
	}
}

// TestSmoothProgressiveRecovery walks Closed -> Open -> HalfOpen -> Closed: two
// failures trip it, enough healthy probes dilute the ratio back under threshold
// and start the half-open round, and a healthy call past the recover window
// closes it.
func TestSmoothProgressiveRecovery(t *testing.T) {
	b := newSmooth(t, smoothSpec())

	for i := range 2 {
		p, ok := b.Allow()
		if !ok {
			t.Fatalf("closed should admit, call %d", i)
		}
		b.Record(p, false, 0)
	}
	if s := b.Stats().State; s != StateOpen {
		t.Fatalf("state = %v, want open after the ratio crosses the threshold", s)
	}

	// Open admits probes; three successes bring 2/5 = 0.4 under 0.5, so the
	// breaker starts a half-open round.
	for i := range 3 {
		p, ok := b.Allow()
		if !ok {
			t.Fatalf("open should admit a probe, call %d", i)
		}
		b.Record(p, true, 0)
	}
	if s := b.Stats().State; s != StateHalfOpen {
		t.Fatalf("state = %v, want half_open once healthy", s)
	}

	// Past the recover window a healthy outcome closes the circuit.
	time.Sleep(20 * time.Millisecond)
	p, ok := b.Allow()
	if !ok {
		t.Fatal("half-open should admit a call")
	}
	b.Record(p, true, 0)
	if s := b.Stats().State; s != StateClosed {
		t.Fatalf("state = %v, want closed after the recover window", s)
	}
}

// TestSmoothHalfOpenReopens pins that an unhealthy outcome during the ramp
// re-opens the circuit immediately, without waiting for the recover window.
func TestSmoothHalfOpenReopens(t *testing.T) {
	spec := smoothSpec()
	spec.RecoverDuration = time.Hour // the recover window must not close it here
	b := newSmooth(t, spec)

	for range 2 {
		p, _ := b.Allow()
		b.Record(p, false, 0)
	}
	for i := range 3 {
		p, ok := b.Allow()
		if !ok {
			t.Fatalf("open should admit a probe, call %d", i)
		}
		b.Record(p, true, 0)
	}
	if s := b.Stats().State; s != StateHalfOpen {
		t.Fatalf("state = %v, want half_open", s)
	}

	// 2 failures + 3 successes in the window; one more failure is 3/6 = 0.5,
	// at the threshold, so the half-open round re-opens.
	p, ok := b.Allow()
	if !ok {
		t.Fatal("half-open should admit a call")
	}
	b.Record(p, false, 0)
	if s := b.Stats().State; s != StateOpen {
		t.Fatalf("state = %v, want open after an unhealthy ramp call", s)
	}
}
