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
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/spring/gs"
)

type recordingDriver struct {
	calls int
	last  Config
}

func (d *recordingDriver) CreatePool(c Config) (Pool, error) {
	d.calls++
	d.last = c
	return DefaultDriver{}.CreatePool(c)
}

type tagObserver struct {
	tag   string
	mu    *sync.Mutex
	trace *[]string
	wg    *sync.WaitGroup
}

func (o *tagObserver) OnSubmit(name string, task func()) func() {
	return func() {
		o.mu.Lock()
		*o.trace = append(*o.trace, o.tag+":"+name+":before")
		o.mu.Unlock()
		task()
		o.mu.Lock()
		*o.trace = append(*o.trace, o.tag+":"+name+":after")
		o.mu.Unlock()
		o.wg.Done()
	}
}

func TestInstanceWiringAndIsolation(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.io.size", "2")
		app.Property("spring.ants.io.nonblocking", "true")
		app.Property("spring.ants.cpu.size", "8")
	}).RunTest(t, func(ts *struct {
		IO     Pool   `autowire:"io"`
		CPU    Pool   `autowire:"cpu"`
		Driver Driver `autowire:"?"`
	}) {
		if ts.IO == nil || ts.CPU == nil {
			t.Fatal("expected both io and cpu Pool beans")
		}
		if ts.Driver != nil {
			t.Fatal("no Driver bean should be registered by default")
		}
		if ts.IO.Cap() != 2 || ts.CPU.Cap() != 8 {
			t.Fatalf("caps = io:%d cpu:%d, want 2 and 8", ts.IO.Cap(), ts.CPU.Cap())
		}
	})
}

func TestProvidedDriverIsUsed(t *testing.T) {
	d := &recordingDriver{}
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.main.size", "4")
		app.Provide(func() Driver { return d })
	}).RunTest(t, func(ts *struct {
		Main Pool `autowire:"main"`
	}) {
		if ts.Main == nil {
			t.Fatal("expected main Pool bean")
		}
		if d.calls != 1 || d.last.Size != 4 {
			t.Fatalf("driver calls=%d last.Size=%d, want 1 and 4", d.calls, d.last.Size)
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
		Main Pool `autowire:"main"`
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
		Pools map[string]Pool `autowire:"?"`
	}) {
		if len(ts.Pools) != 0 {
			t.Fatalf("expected 0 pools when spring.ants is unconfigured, got %d", len(ts.Pools))
		}
	})
}

func TestPoolObserverCollectionAndOrder(t *testing.T) {
	var mu sync.Mutex
	var trace []string
	var wg sync.WaitGroup
	wg.Add(2)

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.work.size", "2")
		app.Provide(&tagObserver{tag: "first", mu: &mu, trace: &trace, wg: &wg}).Name("obs1").Export(gs.As[PoolObserver]())
		app.Provide(&tagObserver{tag: "second", mu: &mu, trace: &trace, wg: &wg}).Name("obs2").Export(gs.As[PoolObserver]())
	}).RunTest(t, func(ts *struct {
		Work Pool `autowire:"work"`
	}) {
		if err := ts.Work.Submit(func() {
			mu.Lock()
			trace = append(trace, "task")
			mu.Unlock()
		}); err != nil {
			t.Fatalf("Submit: %v", err)
		}
		wg.Wait()

		mu.Lock()
		got := slices.Clone(trace)
		mu.Unlock()

		if !slices.Contains(got, "first:work:before") || !slices.Contains(got, "second:work:before") || !slices.Contains(got, "task") {
			t.Fatalf("expected both observers and task in trace, got %v", got)
		}
		if len(got) != 5 {
			t.Fatalf("expected 5 trace events (2 before + task + 2 after), got %v", got)
		}
	})
}

func TestCustomObserverOverridesDefaultOTel(t *testing.T) {
	obs := &recordingObserver{}
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.ants.main.size", "2")
		app.Provide(func() Observer { return obs })
	}).RunTest(t, func(ts *struct {
		Main Pool `autowire:"main"`
	}) {
		done := make(chan struct{})
		if err := ts.Main.Submit(func() { close(done) }); err != nil {
			t.Fatalf("Submit: %v", err)
		}
		<-done
	})

	if len(obs.registered) != 1 || obs.registered[0] != "main" {
		t.Fatalf("registered = %v, want [main]", obs.registered)
	}
	if len(obs.submits) != 1 || obs.submits[0] != "main:ok" {
		t.Fatalf("submits = %v, want [main:ok]", obs.submits)
	}
	if obs.unregCalled != 1 {
		t.Fatalf("expected destroy hook to unregister stats observer once, got %d", obs.unregCalled)
	}
}

func TestDestroyReleaseTimeoutWaitsForInFlightTask(t *testing.T) {
	var finished atomic.Bool
	raw, err := DefaultDriver{}.CreatePool(Config{Size: 1})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	pool := newObservedPool(raw, "graceful", nil, nil)

	started := make(chan struct{})
	if err := pool.Submit(func() {
		close(started)
		time.Sleep(80 * time.Millisecond)
		finished.Store(true)
	}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	<-started

	if err := destroyPool(pool, Config{ReleaseTimeout: time.Second}); err != nil {
		t.Fatalf("destroyPool with ReleaseTimeout: %v", err)
	}
	if !finished.Load() {
		t.Fatal("expected ReleaseTimeout to wait until the in-flight task finished")
	}
}
