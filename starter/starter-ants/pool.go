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

// pool.go defines the Pool contract, the PoolObserver task-wrapping seam, and
// the observedPool wrapper that applies both task observers and metrics.

package StarterAnts

import (
	"fmt"
	"sync"
	"time"
)

// Pool is the abstract interface for a goroutine pool. It exposes the minimal
// surface needed to submit work and observe pool state, without tying callers
// to *ants.Pool. This lets users swap pool implementations (or wrap them via a
// custom Driver) without changing autowire targets.
type Pool interface {
	// Submit enqueues a task. Returns an error when the pool is closed or
	// overloaded (in nonblocking mode or when max-blocking-tasks is exceeded).
	Submit(task func()) error

	// Running returns the number of currently executing workers.
	Running() int

	// Free returns the number of idle workers, or -1 for unbounded pools.
	Free() int

	// Cap returns the pool capacity, or -1 for unbounded pools.
	Cap() int

	// Waiting returns the number of tasks blocked waiting for a worker.
	Waiting() int

	// Release closes the pool and releases all workers.
	Release()
}

// releaseTimeoutPool is an optional capability implemented by pools (such as
// antsPool) that support waiting for in-flight workers on shutdown.
type releaseTimeoutPool interface {
	ReleaseTimeout(timeout time.Duration) error
}

// PoolObserver observes task lifecycle events on a pool. Multiple observers
// can be registered as beans implementing this interface — the starter
// collects them and wraps every task through the chain.
//
// The OnSubmit callback is the key extension point: it receives the raw task
// and returns a (possibly wrapped) task. Typical use cases:
//
//   - Tracing: wrap task to carry a span context across the goroutine boundary.
//   - Logging: wrap task to log duration or attach request fields.
//   - Rate limiting: wrap task to apply a per-pool rate limiter.
type PoolObserver interface {
	// OnSubmit wraps a task before it is submitted to the pool.
	// name is the pool's bean name (the map key under spring.ants).
	// The returned func() replaces the original task; return the original
	// unchanged for pass-through.
	OnSubmit(name string, task func()) func()
}

// observedPool wraps a Pool to route Submit through the folded PoolObserver
// chain, count Submit outcomes via Observer, and unregister stats gauges when
// the pool is released.
type observedPool struct {
	Pool
	instanceName string
	chain        func(task func()) func()
	obs          Observer
	off          func()
	unregister   sync.Once
}

func newObservedPool(pool Pool, instanceName string, observers []PoolObserver, obs Observer) *observedPool {
	op := &observedPool{
		Pool:         pool,
		instanceName: instanceName,
		chain:        foldObservers(instanceName, observers),
		obs:          obs,
	}
	if obs != nil {
		if off, err := obs.ObserveStats(instanceName, func() Stats {
			return Stats{
				Cap:     int64(pool.Cap()),
				Running: int64(pool.Running()),
				Free:    int64(pool.Free()),
				Waiting: int64(pool.Waiting()),
			}
		}); err == nil {
			op.off = off
		}
	}
	return op
}

func (p *observedPool) Submit(task func()) error {
	if p.chain != nil {
		task = p.chain(task)
	}
	err := p.Pool.Submit(task)
	if p.obs != nil {
		p.obs.Submit(p.instanceName, submitStatus(err))
	}
	return err
}

func (p *observedPool) closeObserver() {
	p.unregister.Do(func() {
		if p.off != nil {
			p.off()
			p.off = nil
		}
	})
}

func (p *observedPool) Release() {
	p.closeObserver()
	p.Pool.Release()
}

func (p *observedPool) ReleaseTimeout(timeout time.Duration) error {
	p.closeObserver()
	if rp, ok := p.Pool.(releaseTimeoutPool); ok {
		return rp.ReleaseTimeout(timeout)
	}
	p.Pool.Release()
	return nil
}

func (p *observedPool) String() string {
	return fmt.Sprintf("pool:%s", p.instanceName)
}

// foldObservers folds the resolved observer beans into a single wrap function
// that applies every observer's OnSubmit in order, with the caller's original
// task innermost. Observers come from the container as a collected []PoolObserver
// and are snapshotted once at pool build time, so the chain is fixed for the
// pool's lifetime. With no observers it returns nil so Submit incurs zero
// wrapper overhead.
func foldObservers(instanceName string, observers []PoolObserver) func(task func()) func() {
	if len(observers) == 0 {
		return nil
	}
	copied := make([]PoolObserver, len(observers))
	copy(copied, observers)
	return func(task func()) func() {
		wrapped := task
		for _, o := range copied {
			wrapped = o.OnSubmit(instanceName, wrapped)
		}
		return wrapped
	}
}
