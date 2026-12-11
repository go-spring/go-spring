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

// Package gopool is the goroutine-pool family's shared contract: the [Pool]
// a starter registers and the [Observer] metric seam with its default
// OTel-backed adapter.
//
// The split of labor mirrors the redis family: this package owns the command
// path — what every pool implementation must mean. [Pool] wraps task
// submission in goutil.Task, reports every outcome through an [Observer] and
// owns the stats registration's lifetime, so a backend cannot forget either. A
// starter owns everything backend-shaped: construction, configuration, the
// native errors' translation onto [ErrPoolOverload] and [ErrPoolClosed], and
// the [Terminal] — the seam that enqueues one prepared task.
//
// [Pool] is a struct rather than an interface because an interface method
// cannot take type parameters while a concrete type's method can: that is what
// lets [Pool.SubmitValue] exist as a method.
package gopool

import (
	"context"
	"errors"

	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// Submit outcomes. A terminal translates its native overload and closed errors
// onto these, so callers and the submit metric stay backend-independent.
var (
	ErrPoolOverload = errors.New("goroutine pool overloaded")
	ErrPoolClosed   = errors.New("goroutine pool closed")
)

// Terminal is the backend seam a starter implements: handed a task goutil
// already prepared, enqueue it on the backend's workers. It reports rejection
// with [ErrPoolOverload] or [ErrPoolClosed] — its native errors translated —
// and any other error as is. Everything a task means (its ctx, panic
// recovery, completion handle) and everything a pool reports happen above it,
// in [Pool].
type Terminal interface {
	// Submit enqueues task on a pooled worker, or returns the rejection.
	Submit(task func()) error

	// Stats returns the backend's point-in-time state.
	Stats() Stats

	// Release closes the backend and releases all workers.
	Release()
}

// Pool is the family's goroutine pool: the submit surface, the metrics and
// the stats registration around a starter's [Terminal]. Callers autowire it
// as *Pool; a starter's Driver returns it.
type Pool struct {
	// Name is the instance name, and the label of this pool's metrics.
	Name string

	// terminal is the starter's enqueue seam.
	terminal Terminal
	// observer receives submit outcomes; nil disables metrics.
	observer Observer
	// off unregisters the stats gauges on Release; nil when metrics are off.
	off func()
}

// NewPool assembles a pool over a terminal. A nil terminal is a construction
// error. The stats gauges are registered here, at construction, so a pool is
// visible before its first submit and a refused registration fails the
// construction instead of being dropped — in which case the terminal is
// released, because a pool that was never built owns nothing. A nil observer
// is the single "off" switch.
func NewPool(name string, terminal Terminal, observer Observer) (*Pool, error) {
	if terminal == nil {
		return nil, errutil.Explain(nil, "gopool: nil terminal for pool %q", name)
	}
	p := &Pool{Name: name, terminal: terminal, observer: observer}
	if observer != nil {
		off, err := observer.ObserveStats(name, terminal.Stats)
		if err != nil {
			terminal.Release()
			return nil, errutil.Explain(err, "gopool: register stats of pool %q", name)
		}
		p.off = off
	}
	return p, nil
}

// Submit schedules task on a pooled worker, mirroring goutil.Go: task
// receives ctx (detached from its cancellation when mode is
// goutil.DetachCancel), a panic in task is recovered and reported through
// goutil.OnPanic, and the returned handle's Wait blocks until task returns.
//
// When the task is not accepted the handle is nil and the error is
// [ErrPoolOverload] (nonblocking mode or the blocking-queue bound is
// exceeded) or [ErrPoolClosed] (the pool was released), so the caller can
// decide synchronously how to degrade.
func (p *Pool) Submit(ctx context.Context, task func(ctx context.Context), mode goutil.CancelMode) (*goutil.Status, error) {
	s, run := goutil.Task(ctx, task, mode)
	if err := p.submit(run); err != nil {
		return nil, err
	}
	return s, nil
}

// SubmitValue is [Pool.Submit] for a task that returns a value, mirroring
// goutil.GoValue: Wait returns the task's value and error, and a panic in f
// comes back as the error from Wait.
func (p *Pool) SubmitValue[T any](ctx context.Context, f goutil.GoValueFunc[T], mode goutil.CancelMode) (*goutil.ValueStatus[T], error) {
	s, run := goutil.TaskValue(ctx, f, mode)
	if err := p.submit(run); err != nil {
		return nil, err
	}
	return s, nil
}

// submit enqueues one prepared task and reports the outcome under the pool's
// name.
func (p *Pool) submit(run func()) error {
	err := p.terminal.Submit(run)
	if p.observer != nil {
		p.observer.Submit(p.Name, SubmitStatus(err))
	}
	return err
}

// Stats returns one point-in-time snapshot of the pool's state.
func (p *Pool) Stats() Stats { return p.terminal.Stats() }

// Release closes the pool, releases all workers and unregisters the stats
// gauges.
func (p *Pool) Release() {
	if p.off != nil {
		p.off()
	}
	p.terminal.Release()
}

// Stats is one pool instance's point-in-time state, read in a single call so
// the four numbers are coherent with each other.
type Stats struct {
	// Cap is the configured worker capacity, or -1 for unbounded pools.
	Cap int
	// Running is the number of currently executing workers.
	Running int
	// Free is the number of idle workers, or -1 for unbounded pools.
	Free int
	// Waiting is the number of tasks blocked waiting for a worker.
	Waiting int
}
