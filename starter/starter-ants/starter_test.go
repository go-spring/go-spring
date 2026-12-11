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
	"strings"
	"sync"
	"testing"

	"go-spring.org/cloud/gopool"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/goutil"
)

// recordingObserver is the metric-seam fake: it records what the pool reports
// so the wiring tests can assert the starter handed the Observer through.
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

func (o *recordingObserver) ObserveStats(instance string, _ func() gopool.Stats) (func(), error) {
	o.mu.Lock()
	o.registered = append(o.registered, instance)
	o.mu.Unlock()
	return func() {
		o.mu.Lock()
		o.unregCalled++
		o.mu.Unlock()
	}, nil
}

type recordingDriver struct {
	calls int
	last  Config
}

func (d *recordingDriver) CreatePool(ctx context.Context, name string, c Config, obs gopool.Observer) (*gopool.Pool, error) {
	d.calls++
	d.last = c
	return DefaultDriver{}.CreatePool(ctx, name, c, obs)
}

func TestInstanceWiringAndIsolation(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.io.size", "2")
		app.Property("spring.ants.io.nonblocking", "true")
		app.Property("spring.ants.cpu.size", "8")
	}).RunTest(t, func(ts *struct {
		IO     *gopool.Pool `autowire:"io"`
		CPU    *gopool.Pool `autowire:"cpu"`
		Driver Driver       `autowire:""`
	}) {
		if ts.IO == nil || ts.CPU == nil {
			t.Fatal("expected both io and cpu Pool beans")
		}
		switch ts.Driver.(type) {
		case DefaultDriver, *DefaultDriver:
		default:
			t.Fatalf("default Driver bean = %T, want DefaultDriver", ts.Driver)
		}
		if io, cpu := ts.IO.Stats(), ts.CPU.Stats(); io.Cap != 2 || cpu.Cap != 8 {
			t.Fatalf("caps = io:%d cpu:%d, want 2 and 8", io.Cap, cpu.Cap)
		}
	})
}

// TestOwnDriverMustBeNamed pins that an application's own Driver bean does not
// displace the bundled default: the starter registers [DefaultDriver]
// unconditionally, so with both in the container an entry that leaves
// ${driver} empty is ambiguous and fails — naming the candidates — until the
// entry says which one to use.
func TestOwnDriverMustBeNamed(t *testing.T) {
	err := gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.main.size", "4")
		app.Provide(func() Driver { return &recordingDriver{} }).Name("corp")
	}).Validate()
	if err == nil {
		t.Fatal("expected an ambiguity error with two Driver beans and an empty ${driver}")
	}
	if !strings.Contains(err.Error(), "found 2 beans") {
		t.Fatalf("expected the error to name the two candidates, got: %v", err)
	}
}

// A custom Driver decides what its pools are: it builds on DefaultDriver
// with the configuration it wants.
type sizingDriver struct{}

func (sizingDriver) CreatePool(ctx context.Context, name string, c Config, obs gopool.Observer) (*gopool.Pool, error) {
	c.Size = 1
	return DefaultDriver{}.CreatePool(ctx, name, c, obs)
}

func TestCustomDriverShapesPool(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.main.size", "4")
		app.Property("spring.ants.main.driver", "sizing")
		app.Provide(func() Driver { return sizingDriver{} }).Name("sizing")
	}).RunTest(t, func(ts *struct {
		Main *gopool.Pool `autowire:"main"`
	}) {
		// Configured as 4, built as 1: the Driver's answer is what gets registered.
		if got := ts.Main.Stats().Cap; got != 1 {
			t.Fatalf("cap = %d, want 1 (custom driver resized the pool)", got)
		}
	})
}

func TestNamedDriverSelection(t *testing.T) {
	var plain, corp recordingDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.main.size", "4")
		app.Property("spring.ants.main.driver", "corp")
		app.Provide(func() Driver { return &plain }).Name("plain")
		app.Provide(func() Driver { return &corp }).Name("corp")
	}).RunTest(t, func(ts *struct {
		Main *gopool.Pool `autowire:"main"`
	}) {
		if ts.Main == nil {
			t.Fatal("expected main Pool bean")
		}
		if corp.calls != 1 || plain.calls != 0 {
			t.Fatalf("named selection dispatched to corp=%d plain=%d, want 1 and 0", corp.calls, plain.calls)
		}
	})
}

func TestNoPropertiesRegistersNoPool(t *testing.T) {
	gs.Web(false).RunTest(t, func(ts *struct {
		Pools map[string]*gopool.Pool `autowire:"?"`
	}) {
		if len(ts.Pools) != 0 {
			t.Fatalf("expected 0 pools when spring.ants is unconfigured, got %d", len(ts.Pools))
		}
	})
}

func TestCustomObserverOverridesDefaultOTel(t *testing.T) {
	obs := &recordingObserver{}
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.main.size", "2")
		app.Provide(func() gopool.Observer { return obs })
	}).RunTest(t, func(ts *struct {
		Main *gopool.Pool `autowire:"main"`
	}) {
		if _, err := ts.Main.Submit(t.Context(), func(context.Context) {}, goutil.InheritCancel); err != nil {
			t.Fatalf("Submit: %v", err)
		}
		// The application's Observer bean is the one the pool reports through.
		if len(obs.registered) != 1 || obs.registered[0] != "main" {
			t.Fatalf("registered = %v, want [main]", obs.registered)
		}
		if len(obs.submits) != 1 || obs.submits[0] != "main:ok" {
			t.Fatalf("submits = %v, want [main:ok]", obs.submits)
		}
	})
}
