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
	"sync/atomic"
	"time"

	"go-spring.org/cloud/gopool"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-ants"
	"go-spring.org/stdlib/goutil"
)

// panics counts task panics reported through the shared goutil panic chain,
// proving the starter bridges pool-task panics into it.
var panics atomic.Int64

func init() {
	// Observe the shared panic chain: pool-task panics are bridged into
	// goutil.ReportPanic by the pool's task wrapper, so every recover site
	// (goroutines, handlers, pool tasks) lands in one stream.
	prev := goutil.OnPanic
	goutil.OnPanic = func(ctx context.Context, info goutil.PanicInfo) {
		panics.Add(1)
		log.Warn(ctx, log.TagAppDef, "recovered panic", log.Any("panic", info.Panic))
		prev(ctx, info)
	}
}

type Service struct {
	IO  *gopool.Pool `autowire:"io"`
	CPU *gopool.Pool `autowire:"cpu"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Main(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: Submit mirrors goutil.Go — the task receives ctx and the
	// returned handle's Wait replaces a caller-side WaitGroup. Submit 100 tasks
	// to the (blocking) cpu pool that each increment a counter, wait on each
	// handle, and confirm all of them ran.
	var counter atomic.Int64
	var handles []*goutil.Status
	for range 100 {
		h, err := s.CPU.Submit(ctx, func(context.Context) {
			counter.Add(1)
		}, goutil.DetachCancel)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "CPU submit failed")
			os.Exit(1)
		}
		handles = append(handles, h)
	}
	for _, h := range handles {
		h.Wait()
	}
	if got := counter.Load(); got != 100 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected 100 tasks to run, got %d", got), "expected 100 tasks to run", log.Int("counter", got))
		os.Exit(1)
	}

	// A task that returns a value uses SubmitValue, mirroring goutil.GoValue.
	sum, err := s.CPU.SubmitValue(ctx, func(context.Context) (int64, error) {
		return counter.Load(), nil
	}, goutil.DetachCancel)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "SubmitValue failed")
		os.Exit(1)
	}
	if got, err := sum.Wait(); got != 100 || err != nil {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected SubmitValue to return 100, got %d, %v", got, err), "unexpected SubmitValue result")
		os.Exit(1)
	}

	// Feature 2: instance isolation — the two named pools are fully independent,
	// which is proven by their distinct capacities coming from configuration.
	io, cpu := s.IO.Stats(), s.CPU.Stats()
	if io.Cap != 2 || cpu.Cap != 8 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("unexpected caps: io=%d cpu=%d", io.Cap, cpu.Cap), "unexpected caps", log.Int("io_cap", io.Cap), log.Int("cpu_cap", cpu.Cap))
		os.Exit(1)
	}

	// Feature 3: nonblocking overload — the `io` pool has capacity 2 and is
	// configured nonblocking, so occupying both workers with a blocking task
	// makes the next Submit return gopool.ErrPoolOverload instead of blocking.
	block := make(chan struct{})
	started := make(chan struct{}, 2)
	var blockers []*goutil.Status
	for range 2 {
		h, err := s.IO.Submit(ctx, func(context.Context) {
			started <- struct{}{}
			<-block
		}, goutil.DetachCancel)
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "IO submit to fill pool failed")
			os.Exit(1)
		}
		blockers = append(blockers, h)
	}
	<-started
	<-started
	if h, err := s.IO.Submit(ctx, func(context.Context) {}, goutil.DetachCancel); !errors.Is(err, gopool.ErrPoolOverload) || h != nil {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected nil handle and ErrPoolOverload on full nonblocking pool, got %v, %v", h, err), "unexpected submit result")
		os.Exit(1)
	}
	fmt.Println("Nonblocking pool correctly rejected submit")
	close(block)
	for _, h := range blockers {
		h.Wait()
	}

	// Feature 4: pool stats. Running/Free/Cap/Waiting are
	// read as one Stats() snapshot (and also exported as OTel gauges).
	fmt.Println("CPU pool:", "running:", cpu.Running,
		"free:", cpu.Free, "cap:", cpu.Cap, "waiting:", cpu.Waiting)

	// Feature 5: panic handling. A task that panics is recovered by the same
	// goutil.Task machinery goutil.Go uses and reported through the shared
	// goutil chain instead of crashing the worker. The report happens before
	// the handle completes, so Wait returning means the panic was seen.
	h, err := s.CPU.Submit(ctx, func(context.Context) {
		panic("boom")
	}, goutil.DetachCancel)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "submit panicking task failed")
		os.Exit(1)
	}
	h.Wait()
	if panics.Load() == 0 {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("expected panic handler to fire, got 0"), "expected panic handler to fire, got 0")
		os.Exit(1)
	}
	fmt.Println("Panic handler fired:", panics.Load(), "times")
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
