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

// engine.go is the bundled engine behind [Guard]: one server instance's
// long-lived state manager. It owns the instance's rate budget, bulkhead and the
// policy generation it materialized. Nothing here allocates a manager per
// request; a request only gets a [Result] and a completion closure that points
// back at the state it borrowed from.

package admission

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/governance/capability/bulkhead"
	kfault "go-spring.org/cloud/governance/capability/fault"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound/chain"
	"go-spring.org/stdlib/errutil"
)

// Option customizes a Guard at construction.
type Option func(*options)

type options struct {
	fault    chain.Fault
	factory  *ratelimit.Factory
	observer Observer
}

// WithFault installs the inbound fault-injection stage. A nil Fault means no
// injection.
func WithFault(f chain.Fault) Option {
	return func(o *options) { o.fault = f }
}

// WithObserver overrides the state-plane observer. A nil observer disables the
// bulkhead metrics; spans and admission outcomes are unaffected.
func WithObserver(o Observer) Option {
	return func(opts *options) { opts.observer = o }
}

// state is one materialized policy generation. A request captures the pointer
// it was admitted under, so a config push that replaces the state cannot change
// the stages a request in flight is settling against.
type state struct {
	policy Policy
	rule   string
	rate   ratelimit.Policy
	kind   string
	bulk   *bulkhead.Bulkhead
}

type server struct {
	id   Identity
	opts options
	mgr  *Manager

	// rate is this instance's counter and rateKind the limiter kind that built
	// it. They live for the guard's lifetime, not for a policy generation: a
	// rule change updates the counter in place, and only a change of limiter
	// kind replaces it.
	rate     ratelimit.Limiter
	rateKind string

	mu     sync.Mutex
	closed bool
	st     *state

	// obs publishes this guard's bulkhead state. The manager injects one for
	// every guard it builds; a standalone [New] resolves its own (nil disables).
	obs Observer

	// observeOnce and observeOff are this instance's own state registration (see
	// observe.go): registered lazily on the first Admit, removed by Close.
	observeOnce sync.Once
	observeOff  func()
}

// New builds a standalone Guard with a fixed policy. It is not connected to a
// [Manager], so the policy never changes; use [Manager.GuardFor] when the
// instance follows a pushed configuration.
//
// An error means the policy cannot be built — a negative max-concurrent, or an
// enabled rate limit naming a kind no provider exports; a valid policy always
// yields a Guard.
func New(id Identity, p Policy, factory *ratelimit.Factory, opts ...Option) (Guard, error) {
	if factory == nil {
		return nil, errutil.Explain(nil, "admission: guard requires a non-nil ratelimit.Factory")
	}
	o := options{factory: factory}
	for _, f := range opts {
		f(&o)
	}
	st, err := buildState(p, "")
	if err != nil {
		return nil, err
	}
	if st.kind != "" {
		if err := o.factory.Validate(st.kind, st.rate); err != nil {
			return nil, errutil.Explain(err, "admission: rate-limit policy for service %q", id.Service)
		}
	}
	rate, err := newRate(o.factory, st.kind, id.Service)
	if err != nil {
		return nil, err
	}
	return &server{
		id: id, opts: o, st: st, obs: o.observer,
		rate:     rate,
		rateKind: st.kind,
	}, nil
}

// newRate builds the counter for scope, or nil when the policy configures no
// rate limit. An unknown kind fails here: building the counter IS the check.
func newRate(m *ratelimit.Factory, kind string, scope string) (ratelimit.Limiter, error) {
	if kind == "" {
		return nil, nil
	}
	return m.NewLimiter(kind, scope)
}

// buildState materializes one generation of the instance's stages.
func buildState(p Policy, rule string) (*state, error) {
	if p.MaxConcurrent < 0 {
		return nil, errutil.Explain(nil, "admission: max-concurrent must be >= 0")
	}
	var bulk *bulkhead.Bulkhead
	if p.MaxConcurrent > 0 {
		b, err := bulkhead.New(p.MaxConcurrent, bulkhead.WithQueueTimeout(p.BulkheadQueueDuration))
		if err != nil {
			return nil, err
		}
		bulk = b
	}
	var kind string
	if p.RateLimit > 0 {
		kind = p.Limiter
	}
	return &state{
		policy: p,
		rule:   rule,
		rate:   p.Policy,
		kind:   kind,
		bulk:   bulk,
	}, nil
}

// Close marks the instance closed, releases its state observer and unregisters
// it from its manager.
func (s *server) Close() error {
	s.closeObserve()
	if s.mgr != nil {
		s.mgr.unregister(s)
	}
	return nil
}

// closeLocal marks the instance closed without reaching back into the manager;
// the manager's own Close uses it while holding the registry's lock.
func (s *server) closeLocal() {
	s.closeObserve()
	s.mu.Lock()
	rate := s.rate
	s.rate, s.rateKind = nil, ""
	s.mu.Unlock()
	if rate != nil {
		_ = rate.Close()
	}
}

// Admit runs the pre-handler stages in their fixed order — bulkhead, rate
// limit, fault — and returns this request's judgment.
func (s *server) Admit(ctx context.Context, req chain.Request) (Result, Done) {
	s.readyObserve()
	s.mu.Lock()
	st, rate := s.st, s.rate
	s.mu.Unlock()
	if st == nil {
		return admitted(st, 0, kfault.Result{}), func() {}
	}

	start := time.Now()

	// Bulkhead: one slot is held for the whole request and returned by Done. A
	// nil stage is no stage at all; the release stays a no-op so the rest of the
	// path is unconditional.
	release := func() {}
	if st.bulk != nil {
		var ok bool
		release, ok = st.bulk.Acquire(ctx)
		if !ok {
			return refused(st, VerdictBulkheadFull, ErrBulkheadFull, st.bulk.QueueTimeout(), start),
				func() {}
		}
	}

	// Rate limit: the request is charged before anything downstream runs. A
	// store failure is not an inbound decision: allow the request rather than
	// turning an unreachable counter backend into an outage.
	rateAllowed := true
	if rate != nil {
		allowed, rateErr := rate.Allow(ctx, st.rate, 1)
		// A store failure is not an inbound decision: allow the request rather
		// than turning an unreachable counter backend into an outage.
		if rateErr == nil {
			rateAllowed = allowed
		}
	}
	if !rateAllowed {
		release()
		return refused(st, VerdictRateLimited, ErrRateLimited, st.policy.MaxWait, start),
			func() {}
	}

	// Fault injection is innermost: it runs only for an admitted request. An
	// injected failure still returns the bulkhead slot the request borrowed.
	if s.opts.fault != nil {
		fr, err := s.opts.fault.Fire(ctx, req)
		if err != nil {
			release()
			r := refused(st, VerdictFaultInjected, err, 0, start)
			// The fault's attribution lives in r.fault, in the fault vocabulary:
			// r.rule is the ADMISSION rule that shaped the verdict, and the two
			// names must not be conflated (a fault rule can name several
			// experiments; an admission rule is one policy entry).
			r.fault = fr
			return r, func() {}
		}
		r := admitted(st, time.Since(start), fr)
		return r, newCompletion(ctx, release)
	}

	return admitted(st, time.Since(start), kfault.Result{}), newCompletion(ctx, release)
}

func admitted(st *state, latency time.Duration, fr kfault.Result) Result {
	r := Result{
		verdict: VerdictAdmitted,
		latency: latency,
		fault:   fr,
	}
	if st != nil {
		r.rule = st.rule
		r.timeout = st.policy.Timeout
	}
	return r
}

func refused(st *state, v Verdict, err error, retryAfter time.Duration, start time.Time) Result {
	r := Result{
		verdict:    v,
		err:        err,
		retryAfter: retryAfter,
		latency:    time.Since(start),
	}
	if st != nil {
		r.rule = st.rule
		r.timeout = st.policy.Timeout
	}
	return r
}

// completion is one request's completion state. It is the only per-request
// allocation the engine makes, and it is not a manager: it holds the bulkhead
// release and an optional deadline fallback.
type completion struct {
	once    sync.Once
	release func()
	timer   atomic.Pointer[time.Timer]
}

// newCompletion returns the request's Done. A context with a deadline arms a
// fallback release so a missing Done cannot leak a bulkhead slot; without a
// deadline the caller must settle.
func newCompletion(ctx context.Context, release func()) Done {
	c := &completion{release: release}
	if dl, ok := ctx.Deadline(); ok {
		if wait := time.Until(dl); wait > 0 {
			c.timer.Store(time.AfterFunc(wait, c.settle))
		}
	}
	return c.settle
}

// settle returns the bulkhead slot. It is exactly-once: a deadline fallback and
// an explicit Done cannot both run.
func (c *completion) settle() {
	c.once.Do(func() {
		if t := c.timer.Load(); t != nil {
			t.Stop()
		}
		c.release()
	})
}

// compile-time assertion.
var _ Guard = (*server)(nil)
