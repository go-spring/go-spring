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

// Package lock defines a framework-agnostic, zero-dependency abstraction for
// distributed locking and leader election.
//
// It answers one question for multi-replica deployments (K8s Deployment with
// replicas > 1, several processes behind a queue, ...): "may this replica run
// this exclusive piece of work right now?". A scheduled job, a singleton
// background worker or a one-off migration acquires a named lock (or wins an
// election) and only the holder proceeds; the others wait or skip.
//
// The seam is the [Locker] interface itself, not a global string-keyed driver
// registry: a lock backend needs a live client (a Redis connection, an
// etcd/consul client), not a declarative policy that can be looked up by name.
// Each backend ships as its own starter module that builds a client and exports
// a Locker bean, so switching backend is a blank-import swap with no change to
// business code. The bundled [MemoryLocker] is an in-process implementation
// with no dependencies, so the framework and its tests run standalone.
//
// [Election] builds leader election on top of any Locker, so the same code elects
// a leader whether it is backed by Redis, etcd, consul or the in-memory locker.
package lock

import (
	"context"
	"errors"
	"time"

	"go-spring.org/stdlib/randutil"
)

// ErrNotHeld is returned by [Lock.Unlock] when the lock is no longer owned by the
// caller — it has expired, been lost, or was already released.
var ErrNotHeld = errors.New("lock: not held by caller")

// ErrLockHeld is a sentinel a backend may return to surface contention as an
// error. Ordinary contention is NOT an error: [Locker.TryAcquire] reports it as
// ok=false with a nil error.
var ErrLockHeld = errors.New("lock: already held")

// Lock is a currently held distributed lock. Implementations must be safe for
// concurrent use, and [Lock.Unlock] must be idempotent.
type Lock interface {
	// Key returns the resource key this lock guards, as the caller passed it —
	// without any backend key prefix.
	Key() string

	// Token returns the unique fencing token identifying this acquisition. A
	// downstream resource can use it to reject writes from a stale holder.
	Token() string

	// Unlock releases the lock. It is idempotent: releasing an already-released
	// or lost lock returns nil. It returns [ErrNotHeld] only when the backend can
	// prove the lock was taken over by someone else.
	Unlock(ctx context.Context) error

	// Lost returns a channel that is closed when the lock is no longer held
	// because its lease expired or renewal failed. A critical section should
	// select on it and abort its work when it fires. The channel never carries a
	// value; it is only closed.
	Lost() <-chan struct{}
}

// Locker acquires distributed locks. Implementations must be safe for concurrent
// use.
type Locker interface {
	// Acquire blocks until the lock for key is held, ctx is done, or a
	// non-retriable error occurs. On success it returns a held [Lock] whose lease
	// is kept alive until Unlock.
	Acquire(ctx context.Context, key string, opts ...Option) (Lock, error)

	// TryAcquire attempts to take the lock once without blocking. ok reports
	// whether it was acquired; when ok is false the lock is held elsewhere and
	// the returned Lock is nil. A non-nil err signals a backend failure, distinct
	// from ordinary contention.
	TryAcquire(ctx context.Context, key string, opts ...Option) (l Lock, ok bool, err error)

	// Close releases backend resources (sessions, background goroutines). It is
	// safe to call more than once. It does not release locks already handed out;
	// callers own their [Lock] handles.
	Close() error
}

// Options controls a single acquisition. A zero Options is normalized to the
// defaults documented on each field.
type Options struct {
	// TTL is the lease duration after which the lock auto-expires if not renewed,
	// so a crashed holder cannot block forever. Defaults to 30s when zero.
	TTL time.Duration

	// RenewInterval is a backend capability, not a portable knob: only backends
	// that own their renewal loop (redis, k8s, memory) honour it. Backends that
	// delegate renewal to an SDK (etcd, consul) fix the cadence themselves, so a
	// positive value is a no-op and a negative one (disable auto-renew) is
	// rejected. Defaults to TTL/3 when zero; where honoured, a negative value
	// disables auto-renew (the lock then expires after TTL regardless of how long
	// the work runs).
	RenewInterval time.Duration

	// RetryInterval is likewise a backend capability: backends with their own
	// acquire/retry loop honour it, while backends that block inside an SDK
	// (etcd, consul) ignore it. Defaults to 100ms when zero.
	RetryInterval time.Duration

	// Token is the fencing token / owner id. Defaults to a random 16-byte hex
	// string when empty, which is what most callers want.
	Token string
}

// Option mutates [Options].
type Option func(*Options)

// WithTTL sets the lease duration.
func WithTTL(d time.Duration) Option { return func(o *Options) { o.TTL = d } }

// WithRenewInterval sets the auto-renew interval; a negative value disables
// renew. Whether the backend honours either depends on its renewal capability —
// see [Options.RenewInterval].
func WithRenewInterval(d time.Duration) Option { return func(o *Options) { o.RenewInterval = d } }

// WithRetryInterval sets the [Locker.Acquire] retry interval under contention.
// Whether the backend honours it depends on its acquire capability — see
// [Options.RetryInterval].
func WithRetryInterval(d time.Duration) Option { return func(o *Options) { o.RetryInterval = d } }

// WithToken sets an explicit fencing token instead of a generated one.
func WithToken(token string) Option { return func(o *Options) { o.Token = token } }

func (o *Options) normalize() {
	if o.TTL <= 0 {
		o.TTL = 30 * time.Second
	}
	if o.RenewInterval == 0 {
		o.RenewInterval = o.TTL / 3
	}
	if o.RetryInterval <= 0 {
		o.RetryInterval = 100 * time.Millisecond
	}
	if o.Token == "" {
		o.Token = randutil.Hex(16) // random fencing token
	}
}

// DefaultOptions is the starter/backend-level default options layered
// beneath the per-acquisition opts. A zero field means "no opinion — use the
// package default", so a backend only populates the fields its config
// actually exposes.
type DefaultOptions struct {
	// TTL is the starter-level lease duration, applied when the acquisition
	// did not pass [WithTTL]. Zero means no opinion.
	TTL time.Duration

	// RenewInterval is the starter-level renew interval, applied when the
	// acquisition did not pass [WithRenewInterval]. Zero means no opinion; any
	// non-zero value is layered, negative included (a starter-wide disabled
	// renew). Like the per-call option it only takes effect on backends that own
	// their renewal loop.
	RenewInterval time.Duration

	// RetryInterval is the starter-level [Locker.Acquire] retry interval,
	// applied when the acquisition did not pass [WithRetryInterval]. Zero
	// means no opinion; backends that block inside an SDK ignore it.
	RetryInterval time.Duration
}

// Resolve normalizes opts with d layered beneath them:
//
//	per-acquisition Option  >  starter DefaultOptions  >  package default
//
// Backends call it at the top of Acquire/TryAcquire, so a starter-level value
// is an overridable default and a per-call
// [WithTTL]/[WithRenewInterval]/[WithRetryInterval] always wins. A backend
// with no starter-level knobs passes a zero DefaultOptions.
//
// DefaultOptions fills only fields the caller left at zero, before
// normalization — so an explicit zero or negative value (e.g. RenewInterval
// < 0 to disable auto-renew) survives the layering.
func Resolve(d DefaultOptions, opts ...Option) Options {
	var o Options
	for _, fn := range opts {
		fn(&o)
	}
	if o.TTL == 0 && d.TTL > 0 {
		o.TTL = d.TTL
	}
	if o.RenewInterval == 0 && d.RenewInterval != 0 {
		o.RenewInterval = d.RenewInterval
	}
	if o.RetryInterval == 0 && d.RetryInterval > 0 {
		o.RetryInterval = d.RetryInterval
	}
	o.normalize()
	return o
}
