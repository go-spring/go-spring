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

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/panjf2000/ants/v2"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterAnts "go-spring.org/starter-ants"
	"go-spring.org/stdlib/goutil"
)

// panics counts task panics reported through the shared goutil panic chain,
// proving the starter bridges pool-task panics into it.
var panics atomic.Int64

func init() {
	// Observe the shared panic chain: pool-task panics are bridged into
	// goutil.ReportPanic by the bundled DefaultDriver, so every recover site
	// (goroutines, handlers, pool tasks) lands in one stream.
	prev := goutil.OnPanic
	goutil.OnPanic = func(ctx context.Context, info goutil.PanicInfo) {
		panics.Add(1)
		log.Warn(ctx, log.TagAppDef, "recovered panic", log.Any("panic", info.Panic))
		prev(ctx, info)
	}
}

// countingObserver is a custom PoolObserver bean demonstrating container
// collection: every pool automatically wraps submitted tasks through it.
type countingObserver struct {
	cpuTasks atomic.Int64
}

func (o *countingObserver) OnSubmit(name string, task func()) func() {
	if name != "cpu" {
		return task
	}
	return func() {
		o.cpuTasks.Add(1)
		task()
	}
}

type Service struct {
	IO       StarterAnts.Pool  `autowire:"io"`
	CPU      StarterAnts.Pool  `autowire:"cpu"`
	Observer *countingObserver `autowire:""`
}

func main() {
	// Register a custom PoolObserver bean so the starter collects it into every
	// pool's observer chain.
	gs.Provide(&countingObserver{}).Export(gs.As[StarterAnts.PoolObserver]())

	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	gs.RunSmoke(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: Submit runs tasks concurrently on the pool. Submit 100 tasks
	// to the (blocking) cpu pool that each increment a counter and confirm all
	// of them ran.
	var counter atomic.Int64
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		err := s.CPU.Submit(func() {
			defer wg.Done()
			counter.Add(1)
		})
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "CPU submit failed")
			os.Exit(1)
		}
	}
	wg.Wait()
	if got := counter.Load(); got != 100 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected 100 tasks to run, got %d", got), "expected 100 tasks to run", log.Int("counter", got))
		os.Exit(1)
	}

	// Feature 2: instance isolation — the two named pools are fully independent,
	// which is proven by their distinct capacities coming from configuration.
	if s.IO.Cap() != 2 || s.CPU.Cap() != 8 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("unexpected caps: io=%d cpu=%d", s.IO.Cap(), s.CPU.Cap()), "unexpected caps", log.Int("io_cap", s.IO.Cap()), log.Int("cpu_cap", s.CPU.Cap()))
		os.Exit(1)
	}

	// Feature 3: nonblocking overload — the `io` pool has capacity 2 and is
	// configured nonblocking, so occupying both workers with a blocking task
	// makes the next Submit return ants.ErrPoolOverload instead of blocking.
	block := make(chan struct{})
	started := make(chan struct{}, 2)
	for range 2 {
		if err := s.IO.Submit(func() {
			started <- struct{}{}
			<-block
		}); err != nil {
			log.Error(ctx, log.TagAppDef, err, "IO submit to fill pool failed")
			os.Exit(1)
		}
	}
	<-started
	<-started
	if err := s.IO.Submit(func() {}); !errors.Is(err, ants.ErrPoolOverload) {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected ErrPoolOverload on full nonblocking pool, got %v", err), "unexpected submit result")
		os.Exit(1)
	}
	fmt.Println("Nonblocking pool correctly rejected submit")
	close(block)

	// Feature 4: pool metrics via Pool interface. Running/Free/Cap/Waiting are
	// read straight off the pool (and also exported as OTel gauges).
	fmt.Println("CPU pool:", "running:", s.CPU.Running(),
		"free:", s.CPU.Free(), "cap:", s.CPU.Cap(), "waiting:", s.CPU.Waiting())

	// Feature 5: panic handling. A task that panics is caught by the pool and
	// reported through the shared goutil chain instead of crashing the worker.
	var pwg sync.WaitGroup
	pwg.Add(1)
	if err := s.CPU.Submit(func() {
		defer pwg.Done()
		panic("boom")
	}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "submit panicking task failed")
		os.Exit(1)
	}
	pwg.Wait()
	// Give the deferred panic handler a moment to run after Done returns.
	time.Sleep(time.Millisecond * 50)
	if panics.Load() == 0 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected panic handler to fire, got 0"), "expected panic handler to fire, got 0")
		os.Exit(1)
	}
	fmt.Println("Panic handler fired:", panics.Load(), "times")

	// Feature 6: PoolObserver — the custom observer bean was collected into the
	// CPU pool's chain and wrapped every submitted task (100 counting + 1 panic).
	if got := s.Observer.cpuTasks.Load(); got != 101 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected observer to see 101 cpu tasks, got %d", got), "unexpected observer count")
		os.Exit(1)
	}
	fmt.Println("PoolObserver observed CPU tasks:", s.Observer.cpuTasks.Load())
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
