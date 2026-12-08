/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *           https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterLockMemory

import (
	"context"
	"testing"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/lock"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

type wired struct {
	Locker     lock.Locker         `autowire:"demo"`
	Indicators []*health.Indicator `autowire:""`
}

// runMemory wires one memory-backed instance through the real module,
// with properties set on top of `spring.lock.demo.backend=memory`.
func runMemory(t *testing.T, properties map[string]string, f func(d *wired)) {
	t.Helper()
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.lock.demo.backend", "memory")
		for k, v := range properties {
			app.Property(k, v)
		}
	}).RunTest(t, f)
}

// TestWired_LockerAndIndicator proves the instance is exported as a
// lock.Locker under its bare name and, by default, contributes one indicator
// named lock-memory:<name> whose probe passes.
func TestWired_LockerAndIndicator(t *testing.T) {
	runMemory(t, nil, func(d *wired) {
		held, ok, err := d.Locker.TryAcquire(context.Background(), "jobs")
		assert.Error(t, err).Nil()
		assert.That(t, ok).True()
		assert.Error(t, held.Unlock(context.Background())).Nil()

		assert.That(t, len(d.Indicators)).Equal(1)
		assert.That(t, d.Indicators[0].Name).Equal("lock-memory:demo")
		assert.Error(t, d.Indicators[0].Probe(context.Background())).Nil()
	})
}

// TestWired_HealthOff proves health=false keeps the instance out of the
// aggregated report while the locker itself is still wired.
func TestWired_HealthOff(t *testing.T) {
	runMemory(t, map[string]string{"spring.lock.demo.health": "false"}, func(d *wired) {
		assert.That(t, d.Locker != nil).True()
		assert.That(t, len(d.Indicators)).Equal(0)
	})
}

// TestWired_Ping proves the keys the other backends accept are accepted here
// too, so switching to memory is a one-value change: ping=true boots and the
// instance works.
func TestWired_Ping(t *testing.T) {
	runMemory(t, map[string]string{"spring.lock.demo.ping": "true", "spring.lock.demo.ping-timeout": "1s"}, func(d *wired) {
		held, err := d.Locker.Acquire(context.Background(), "jobs")
		assert.Error(t, err).Nil()
		assert.Error(t, held.Unlock(context.Background())).Nil()
	})
}

// TestProbe_ReportHeld proves the probe is a real acquire, not a constant:
// while another holder owns the probe key it reports the lock as unavailable,
// and it leaves no hold behind once it passes.
func TestProbe_ReportHeld(t *testing.T) {
	l := &memoryLocker{MemoryLocker: lock.NewMemoryLocker()}
	held, ok, err := l.TryAcquire(context.Background(), probeKey)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	assert.Error(t, l.Probe(context.Background())).NotNil()
	assert.Error(t, held.Unlock(context.Background())).Nil()
	assert.Error(t, l.Probe(context.Background())).Nil()
	_, ok, err = l.TryAcquire(context.Background(), probeKey)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True() // the passing probe released its own hold
}
