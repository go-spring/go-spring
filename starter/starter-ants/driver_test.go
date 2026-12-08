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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/panjf2000/ants/v2"
	"go-spring.org/stdlib/goutil"
)

func TestDefaultDriverBuildsWorkingPool(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(Config{
		Size:           4,
		ExpiryDuration: time.Second,
		PreAlloc:       true,
	})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	if pool.Cap() != 4 {
		t.Fatalf("Cap = %d, want 4", pool.Cap())
	}

	var ran atomic.Int64
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		if err := pool.Submit(func() {
			defer wg.Done()
			ran.Add(1)
		}); err != nil {
			t.Fatalf("Submit: %v", err)
		}
	}
	wg.Wait()
	if ran.Load() != 16 {
		t.Fatalf("ran = %d, want 16", ran.Load())
	}
}

func TestDefaultDriverUnboundedPool(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(Config{
		Size:         0,
		DisablePurge: true,
	})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	if pool.Cap() != -1 {
		t.Fatalf("Cap = %d, want -1 for unbounded pool", pool.Cap())
	}
	if pool.Free() != -1 {
		t.Fatalf("Free = %d, want -1 for unbounded pool", pool.Free())
	}
}

func TestDefaultDriverNonblockingOverload(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(Config{
		Size:        1,
		Nonblocking: true,
	})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	started := make(chan struct{})
	release := make(chan struct{})
	if err := pool.Submit(func() {
		close(started)
		<-release
	}); err != nil {
		t.Fatalf("Submit blocker: %v", err)
	}
	<-started

	if err := pool.Submit(func() {}); !errors.Is(err, ants.ErrPoolOverload) {
		t.Fatalf("Submit on full nonblocking pool = %v, want ants.ErrPoolOverload", err)
	}
	close(release)
}

func TestDefaultDriverBridgesPanicsToGoutil(t *testing.T) {
	prev := goutil.OnPanic
	got := make(chan any, 1)
	goutil.OnPanic = func(_ context.Context, info goutil.PanicInfo) {
		got <- info.Panic
	}
	t.Cleanup(func() { goutil.OnPanic = prev })

	pool, err := DefaultDriver{}.CreatePool(Config{Size: 2})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	if err := pool.Submit(func() {
		panic("driver-boom")
	}); err != nil {
		t.Fatalf("Submit: %v", err)
	}

	select {
	case v := <-got:
		if v != "driver-boom" {
			t.Fatalf("reported panic = %v, want \"driver-boom\"", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for panic report")
	}
}

func TestDefaultDriverSurfacesBuildErrors(t *testing.T) {
	if _, err := (DefaultDriver{}).CreatePool(Config{
		Size:     0,
		PreAlloc: true,
	}); !errors.Is(err, ants.ErrInvalidPreAllocSize) {
		t.Fatalf("CreatePool error = %v, want ants.ErrInvalidPreAllocSize", err)
	}

	if _, err := (DefaultDriver{}).CreatePool(Config{
		Size:           4,
		ExpiryDuration: -time.Second,
	}); !errors.Is(err, ants.ErrInvalidPoolExpiry) {
		t.Fatalf("CreatePool error = %v, want ants.ErrInvalidPoolExpiry", err)
	}
}
