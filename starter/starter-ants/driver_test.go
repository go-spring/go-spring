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
	"go-spring.org/cloud/gopool"
	"go-spring.org/stdlib/goutil"
)

func TestDefaultDriverBuildsWorkingPool(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(t.Context(), "test", Config{
		Size:           4,
		ExpiryDuration: time.Second,
		PreAlloc:       true,
	}, nil)
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	if got := pool.Stats(); got.Cap != 4 {
		t.Fatalf("Stats().Cap = %d, want 4", got.Cap)
	}

	var ran atomic.Int64
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		if _, err := pool.Submit(t.Context(), func(context.Context) {
			defer wg.Done()
			ran.Add(1)
		}, goutil.InheritCancel); err != nil {
			t.Fatalf("Submit: %v", err)
		}
	}
	wg.Wait()
	if ran.Load() != 16 {
		t.Fatalf("ran = %d, want 16", ran.Load())
	}
}

func TestDefaultDriverUnboundedPool(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(t.Context(), "test", Config{
		Size:         0,
		DisablePurge: true,
	}, nil)
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	if got := pool.Stats(); got.Cap != -1 || got.Free != -1 {
		t.Fatalf("Stats() = %+v, want Cap and Free -1 for unbounded pool", got)
	}
}

func TestDefaultDriverNonblockingOverload(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(t.Context(), "test", Config{
		Size:        1,
		Nonblocking: true,
	}, nil)
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	started := make(chan struct{})
	release := make(chan struct{})
	if _, err := pool.Submit(t.Context(), func(context.Context) {
		close(started)
		<-release
	}, goutil.InheritCancel); err != nil {
		t.Fatalf("Submit blocker: %v", err)
	}
	<-started

	// A rejected task yields no handle alongside the family's overload error.
	if s, err := pool.Submit(t.Context(), func(context.Context) {}, goutil.InheritCancel); !errors.Is(err, gopool.ErrPoolOverload) || s != nil {
		t.Fatalf("Submit on full nonblocking pool = (%v, %v), want nil and gopool.ErrPoolOverload", s, err)
	}
	close(release)

	// A released pool reports the family's closed error.
	pool.Release()
	if s, err := pool.Submit(t.Context(), func(context.Context) {}, goutil.InheritCancel); !errors.Is(err, gopool.ErrPoolClosed) || s != nil {
		t.Fatalf("Submit after release = (%v, %v), want nil and gopool.ErrPoolClosed", s, err)
	}
}

func TestDefaultDriverBridgesPanicsToGoutil(t *testing.T) {
	prev := goutil.OnPanic
	got := make(chan any, 1)
	goutil.OnPanic = func(_ context.Context, info goutil.PanicInfo) {
		got <- info.Panic
	}
	t.Cleanup(func() { goutil.OnPanic = prev })

	pool, err := DefaultDriver{}.CreatePool(t.Context(), "test", Config{Size: 2}, nil)
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	s, err := pool.Submit(t.Context(), func(context.Context) {
		panic("driver-boom")
	}, goutil.InheritCancel)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	// The handle still completes when the task panicked.
	s.Wait()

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
	if _, err := (DefaultDriver{}).CreatePool(t.Context(), "test", Config{
		Size:     0,
		PreAlloc: true,
	}, nil); !errors.Is(err, ants.ErrInvalidPreAllocSize) {
		t.Fatalf("CreatePool error = %v, want ants.ErrInvalidPreAllocSize", err)
	}

	if _, err := (DefaultDriver{}).CreatePool(t.Context(), "test", Config{
		Size:           4,
		ExpiryDuration: -time.Second,
	}, nil); !errors.Is(err, ants.ErrInvalidPoolExpiry) {
		t.Fatalf("CreatePool error = %v, want ants.ErrInvalidPoolExpiry", err)
	}
}

type ctxKey struct{}

func TestSubmitValueOnRealPool(t *testing.T) {
	pool, err := DefaultDriver{}.CreatePool(t.Context(), "test", Config{Size: 2}, nil)
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	defer pool.Release()

	// The parent is already canceled; a detached task still receives the
	// parent's values on a live ctx.
	live, cancel := context.WithCancel(t.Context())
	ctx := context.WithValue(live, ctxKey{}, "ping")
	cancel()
	s, err := pool.SubmitValue(ctx, func(ctx context.Context) (string, error) {
		return ctx.Value(ctxKey{}).(string), nil
	}, goutil.DetachCancel)
	if err != nil {
		t.Fatalf("SubmitValue: %v", err)
	}
	if v, err := s.Wait(); v != "ping" || err != nil {
		t.Fatalf("Wait = (%q, %v), want (\"ping\", nil)", v, err)
	}
}
