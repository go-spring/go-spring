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

package StarterLockConsul

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hashicorp/consul/api"
	"go-spring.org/cloud/lock"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterConsul "go-spring.org/starter-consul"
	"go-spring.org/stdlib/errutil"
)

// Consul allows session TTL only in [10s, 86400s]; clamp caller-supplied
// values into this window so a misconfigured TTL cannot make LockOpts reject
// the entire starter at boot.
const (
	minSessionTTL = 10 * time.Second
	maxSessionTTL = 24 * time.Hour

	// tryWaitTime bounds a single non-blocking TryAcquire round-trip. Consul's
	// LockTryOnce still needs a wait window in which to observe contention;
	// small values keep the "try once" latency low while giving the agent time
	// to answer.
	tryWaitTime = 500 * time.Millisecond
)

// consulLocker is the [lock.Locker] backed by a shared *api.Client. It hands
// out per-acquisition *api.Lock handles that each own their own consul session,
// so cancelling one handle never affects another.
type consulLocker struct {
	client           *StarterConsul.Client
	keyPrefix        string
	monitorRetries   int
	monitorRetryTime time.Duration
	defaults         lock.DefaultOptions
	ctx              context.Context
	closeOnce        sync.Once
}

// newConsulLocker builds a locker plus its api.Client from a bound Config,
// normalising the TTL into consul's accepted range. With Ping set it fails
// fast when the agent is unreachable within Settings.Timeout, so a
// misconfigured application never boots with a silently broken lock backend;
// with Ping off (the default) construction skips the probe.
func newConsulLocker(ctx *gs.ContextProvider, c Config) (*consulLocker, error) {
	log.Debug(ctx.Context, log.TagAppDef, "creating consul locker", func() []log.Field {
		return []log.Field{
			log.String("address", c.Address),
			log.String("key_prefix", c.KeyPrefix),
		}
	})

	cli, err := StarterConsul.New(c.Settings)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "lock-consul: create client failed", log.String("address", c.Address))
		return nil, errutil.Explain(err, "lock-consul: create client for %s failed", c.Address)
	}

	kp := c.KeyPrefix
	if kp == "" {
		kp = "lock/"
	}

	l := &consulLocker{
		client:           cli,
		keyPrefix:        kp,
		ctx:              ctx.Context,
		monitorRetries:   c.MonitorRetries,
		monitorRetryTime: c.MonitorRetryTime,
		// Consul manages session renewal internally and blocks in its own acquire
		// loop, so only TTL is a meaningful starter-level default here. The
		// consul [10s, 86400s] floor is applied per acquisition in buildLock, so
		// both the starter default and a per-call WithTTL get clamped the same way.
		defaults: lock.DefaultOptions{TTL: c.TTL},
	}

	if c.Ping {
		// The shared connectivity check: one catalog read. It proves the agent is
		// reachable and the token is valid; whether the token may lock is
		// authorization, which surfaces on first use — the examples/basic/ smoke covers
		// the real lock path. The budget is this instance's own `ping-timeout`.
		pctx, cancel := context.WithTimeout(ctx.Context, c.PingTimeout)
		defer cancel()
		if err := cli.Probe(pctx); err != nil {
			log.Error(ctx.Context, log.TagAppDef, err, "lock-consul: startup probe failed", log.String("address", c.Address))
			return nil, errutil.Explain(err, "lock-consul: startup probe failed: %s", c.Address)
		}
	}

	log.Info(ctx.Context, log.TagAppDef, "create consul locker success", log.String("address", c.Address))
	return l, nil
}

// Acquire blocks until the lock is held, ctx is done, or the backend returns a
// non-retriable error. Contended acquisitions wait inside api.Lock's own
// blocking-query loop; we cancel it by closing stopCh from a ctx watcher.
func (l *consulLocker) Acquire(ctx context.Context, key string, opts ...lock.Option) (lock.Lock, error) {
	o := lock.Resolve(l.defaults, opts...)
	al, err := l.buildLock(ctx, key, o, false)
	if err != nil {
		return nil, err
	}

	stopCh, cancel := ctxStopCh(ctx)
	defer cancel()

	leaderCh, err := al.Lock(stopCh)
	if err != nil {
		return nil, errutil.Explain(err, "lock-consul: acquire %s failed", key)
	}
	if leaderCh == nil {
		// Only happens when stopCh fired first; surface the ctx error so the
		// caller can tell contention from cancellation.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errutil.Explain(nil, "lock-consul: acquire %s returned no leader channel", key)
	}
	return newConsulLock(l.ctx, al, key, o.Token, leaderCh), nil
}

// TryAcquire makes a single non-blocking attempt. ok=false with nil error is
// ordinary contention; err is reserved for genuine backend failures.
func (l *consulLocker) TryAcquire(ctx context.Context, key string, opts ...lock.Option) (lock.Lock, bool, error) {
	o := lock.Resolve(l.defaults, opts...)
	al, err := l.buildLock(ctx, key, o, true)
	if err != nil {
		return nil, false, err
	}

	stopCh, cancel := ctxStopCh(ctx)
	defer cancel()

	leaderCh, err := al.Lock(stopCh)
	if err != nil {
		// api.ErrLockHeld surfaces on a double-acquire of the same *api.Lock;
		// our helper is fresh each call, so this is effectively backend noise.
		if errors.Is(err, api.ErrLockHeld) {
			return nil, false, nil
		}
		return nil, false, errutil.Explain(err, "lock-consul: try-acquire %s failed", key)
	}
	if leaderCh == nil {
		// LockTryOnce returns a nil channel when the lock is held elsewhere or
		// the ctx-derived stopCh fired first.
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		return nil, false, nil
	}
	return newConsulLock(l.ctx, al, key, o.Token, leaderCh), true, nil
}

// Close is idempotent. The api.Client has no Close method; held handles keep
// their own sessions alive on their own goroutines, so there is nothing to
// tear down here except guarding the once-only contract.
func (l *consulLocker) Close() error {
	l.closeOnce.Do(func() {})
	return nil
}

// buildLock constructs a per-acquisition *api.Lock with the shared client. The
// tryOnce flag switches between blocking and single-shot semantics.
//
// It rejects a disabled auto-renew: api.Lock always starts session.RenewPeriodic,
// so a caller asking for an unrenewed lease (RenewInterval < 0) would silently
// get the opposite behavior.
func (l *consulLocker) buildLock(ctx context.Context, key string, o lock.Options, tryOnce bool) (*api.Lock, error) {
	if o.RenewInterval < 0 {
		return nil, errutil.Explain(nil,
			"lock-consul: disabling auto-renew is not supported; consul renews the session at TTL/2")
	}
	// o.TTL is already resolved (per-call WithTTL > starter default > package
	// default) by lock.Resolve. Clamp into consul's accepted [10s, 86400s] window
	// so neither a sub-floor per-call TTL nor the 30s package default is rejected.
	ttl := max(minSessionTTL, min(o.TTL, maxSessionTTL))
	al, err := l.client.NewLock(ctx, &api.LockOptions{
		Key:              l.keyPrefix + key,
		Value:            []byte(o.Token),
		SessionTTL:       fmt.Sprintf("%ds", int(ttl.Round(time.Second).Seconds())),
		SessionName:      "go-spring/lock",
		LockTryOnce:      tryOnce,
		LockWaitTime:     tryWaitTime,
		MonitorRetries:   l.monitorRetries,
		MonitorRetryTime: l.monitorRetryTime,
	})
	if err != nil {
		return nil, errutil.Explain(err, "lock-consul: LockOpts for %s failed", key)
	}
	return al, nil
}

// ctxStopCh translates a context into the <-chan struct{} api.Lock expects. It
// returns a cancel func the caller must invoke on the happy path so the goroutine
// exits promptly even when ctx never fires.
func ctxStopCh(ctx context.Context) (<-chan struct{}, context.CancelFunc) {
	stopCh := make(chan struct{})
	// Use a child context so we can also stop the watcher on Acquire return.
	child, cancel := context.WithCancel(ctx)
	go func() {
		<-child.Done()
		close(stopCh)
	}()
	return stopCh, cancel
}

// consulLock is a currently held lock handle. It wraps a single *api.Lock and
// the leaderCh returned by api.Lock.Lock; both are owned by this handle and
// released once via Unlock.
type consulLock struct {
	al       *api.Lock
	key      string
	token    string
	leaderCh <-chan struct{}
	once     sync.Once
}

func newConsulLock(ctx context.Context, al *api.Lock, key, token string, leaderCh <-chan struct{}) *consulLock {
	h := &consulLock{al: al, key: key, token: token, leaderCh: leaderCh}
	// A closed leaderCh means the lock is no longer held (or a monitor error
	// says we cannot know). Release the handle either way: leaving a
	// still-renewed session behind after Lost() fired would hold the lock
	// forever while the caller has already abandoned the critical section.
	go func() {
		<-leaderCh
		if err := h.release(); err != nil {
			log.Warn(ctx, log.TagAppDef, "lock-consul: release after loss failed",
				log.String("key", key), log.Err(err))
		}
	}()
	return h
}

func (h *consulLock) Key() string           { return h.key }
func (h *consulLock) Token() string         { return h.token }
func (h *consulLock) Lost() <-chan struct{} { return h.leaderCh }

// Unlock releases the lock and destroys its session. It is idempotent: a
// second call returns nil, and api.ErrLockNotHeld is treated as a benign
// "already released" signal rather than surfaced as [lock.ErrNotHeld], because
// consul cannot distinguish "we released it" from "somebody else did".
func (h *consulLock) Unlock(_ context.Context) error { return h.release() }

// release is the once-only unlock shared by the caller and the lost-lock
// watcher.
func (h *consulLock) release() error {
	if h.al == nil { // bare test handles carry no SDK lock
		return nil
	}
	var out error
	h.once.Do(func() {
		if err := h.al.Unlock(); err != nil && !errors.Is(err, api.ErrLockNotHeld) {
			out = errutil.Explain(err, "lock-consul: unlock %s failed", h.key)
			// Fall through to Destroy — best-effort session cleanup even on error.
		}
		// Destroy is best-effort: it fails with ErrLockInUse if another party
		// grabbed the key between Unlock and Destroy, which is not our problem.
		_ = h.al.Destroy()
	})
	return out
}
