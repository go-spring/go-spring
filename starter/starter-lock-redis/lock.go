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

package StarterLockRedis

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/lock"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// unlockScript releases the key only when it still carries the caller's token
// (compare-and-DEL). It returns:
//
//	1  — key existed with the caller's token and was deleted.
//	0  — key did not exist (already released/expired).
//	-1 — key exists but is owned by a different token (proof of takeover).
//
// The three-way return lets Unlock distinguish "no-op" from "someone else owns
// it now" without a separate GET round-trip.
const unlockLua = `
if redis.call('get', KEYS[1]) == ARGV[1] then
    return redis.call('del', KEYS[1])
end
if redis.call('exists', KEYS[1]) == 1 then
    return -1
end
return 0
`

// renewScript extends the key's TTL only if the caller still owns it.
// Returns 1 on success, 0 when the key is gone or now owned by someone else —
// which the renew loop treats as "lock lost".
const renewLua = `
if redis.call('get', KEYS[1]) == ARGV[1] then
    return redis.call('pexpire', KEYS[1], ARGV[2])
end
return 0
`

var (
	unlockSHA = scriptSHA(unlockLua)
	renewSHA  = scriptSHA(renewLua)
)

// scriptSHA is the EVALSHA handle of a script — the SHA1 hex Redis uses as a
// script's identity.
func scriptSHA(script string) string {
	sum := sha1.Sum([]byte(script))
	return hex.EncodeToString(sum[:])
}

// eval runs a script by EVALSHA, falling back to EVAL (which teaches the
// server) when the script is not cached, and returns its integer reply.
func eval(ctx context.Context, c *gredis.Client, script, sha string, keys []string, args ...any) (int64, error) {
	argv := append([]any{sha, len(keys)}, keyArgs(keys)...)
	argv = append(argv, args...)
	v, err := c.NewCommand("EVALSHA", argv...).Result(ctx)
	if err != nil && strings.Contains(err.Error(), "NOSCRIPT") {
		argv = append([]any{script, len(keys)}, keyArgs(keys)...)
		argv = append(argv, args...)
		v, err = c.NewCommand("EVAL", argv...).Result(ctx)
	}
	if err != nil {
		return 0, err
	}
	return asInt64(v)
}

func keyArgs(keys []string) []any {
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = k
	}
	return out
}

// asInt64 converts the drivers' integer replies (both hand back int64 for a
// Lua integer; be liberal about the neighbours).
func asInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case []byte:
		return strconv.ParseInt(string(n), 10, 64)
	case string:
		return strconv.ParseInt(n, 10, 64)
	default:
		return 0, gredis.ErrNil
	}
}

// redisLocker implements lock.Locker on top of the family *gredis.Client using the
// SET NX PX / compare-and-DEL / compare-and-PEXPIRE Redlock-single-node
// pattern. Multi-node Redlock is not implemented: the common case is a single
// Redis (single, sentinel-failover, or a single cluster), and callers who need
// stronger guarantees than a single Redis provides should reach for etcd/consul
// backends via a blank-import swap.
type redisLocker struct {
	cfg    Config
	client *gredis.Client
	ctx    context.Context

	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// newRedisLocker builds a locker over an already-constructed family client.
// The client's lifecycle (Ping, Close, ...) is owned by the redis starter;
// this locker never closes it.
func newRedisLocker(ctx *gs.ContextProvider, c Config, client *gredis.Client) (*redisLocker, error) {
	if err := validateConfig(c); err != nil {
		return nil, err
	}
	log.Debug(ctx.Context, log.TagAppDef, "creating redis locker", func() []log.Field {
		return []log.Field{
			log.String("client", c.Client),
			log.String("key_prefix", c.KeyPrefix),
		}
	})
	log.Info(ctx.Context, log.TagAppDef, "create redis locker success", log.String("client", c.Client))
	return &redisLocker{
		cfg:    c,
		client: client,
		ctx:    ctx.Context,
		stop:   make(chan struct{}),
	}, nil
}

// validateConfig rejects a starter-level renew interval that is not shorter
// than the lease: the first refresh would arrive only after the lease had
// already expired, so every acquisition would be unrenewable. Zero means "use
// the package default (TTL/3)" and a negative value disables auto-renew, so
// both are left alone.
//
// It validates only this starter's own config. A per-call
// lock.WithRenewInterval is the caller's to get right.
func validateConfig(c Config) error {
	o := lock.Resolve(lock.DefaultOptions{TTL: c.TTL, RenewInterval: c.RenewInterval})
	if o.RenewInterval > 0 && o.RenewInterval >= o.TTL {
		return errutil.Explain(nil,
			"lock-redis: renew-interval %s must be shorter than ttl %s", o.RenewInterval, o.TTL)
	}
	return nil
}

// key applies KeyPrefix so multiple apps can safely share a Redis instance.
func (l *redisLocker) key(k string) string { return l.cfg.KeyPrefix + k }

// defaults translates the starter config into the lock package's three-tier
// default layer (per-call Option > starter DefaultOptions > package default). lock.Resolve
// injects these beneath caller-supplied opts, so this starter's ttl / renew-interval
// / retry-interval act as overridable defaults rather than fixed values.
func (l *redisLocker) defaults() lock.DefaultOptions {
	return lock.DefaultOptions{
		TTL:           l.cfg.TTL,
		RenewInterval: l.cfg.RenewInterval,
		RetryInterval: l.cfg.RetryInterval,
	}
}

// TryAcquire attempts a single SET key token NX PX ttl. On success it registers
// a handle and, when auto-renew is enabled, spawns a renewLoop goroutine to
// extend the lease until Unlock or Locker.Close.
func (l *redisLocker) TryAcquire(ctx context.Context, key string, opts ...lock.Option) (lock.Lock, bool, error) {
	o := lock.Resolve(l.defaults(), opts...)
	fullKey := l.key(key)

	ttlMillis := o.TTL.Milliseconds()
	if ttlMillis <= 0 {
		ttlMillis = 1
	}
	// SET ... NX answers a nil reply when the key is taken — a miss, not an
	// error. The family client surfaces that miss as gredis.ErrNil (its one
	// sentinel for "key absent"), while the reply itself is nil.
	v, err := l.client.NewCommand("SET", fullKey, o.Token, "NX", "PX", ttlMillis).Result(ctx)
	if errors.Is(err, gredis.ErrNil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if v == nil {
		return nil, false, nil
	}

	h := &redisLock{
		locker:   l,
		key:      key,
		storeKey: fullKey,
		token:    o.Token,
		lost:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	if o.RenewInterval > 0 {
		l.wg.Add(1)
		go l.renewLoop(h, o.TTL, o.RenewInterval)
	}
	return h, true, nil
}

// Acquire polls TryAcquire until it succeeds or ctx ends. It matches the
// MemoryLocker contract: contention returns after a bounded sleep, backend
// errors surface immediately.
func (l *redisLocker) Acquire(ctx context.Context, key string, opts ...lock.Option) (lock.Lock, error) {
	o := lock.Resolve(l.defaults(), opts...)
	for {
		held, ok, err := l.TryAcquire(ctx, key, opts...)
		if err != nil {
			return nil, err
		}
		if ok {
			return held, nil
		}
		t := time.NewTimer(o.RetryInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-l.stop:
			t.Stop()
			return nil, context.Canceled
		case <-t.C:
		}
	}
}

// Close signals every renew goroutine to exit and waits for them. It does not
// touch handed-out Lock handles (their Unlock stays idempotent) and does not
// close the underlying family client — the redis starter owns that.
func (l *redisLocker) Close() error {
	l.stopOnce.Do(func() {
		close(l.stop)
	})
	l.wg.Wait()
	return nil
}

// renewLoop refreshes the lease every `every` until the handle is unlocked,
// the locker is closed, or ownership can no longer be proven — at which point
// the handle's lost channel fires.
//
// Ownership stops being provable in two ways. Redis may answer the refresh
// with 0 (the key is gone or another token took it over); or the refresh may
// keep failing until the last successful one is older than the TTL, by which
// point Redis has expired (or may have expired) the key even though we cannot
// ask. The second case is why the loop tracks lastRenew: without it, a
// partitioned or wedged backend would leave the holder believing it still owns
// a lease that is long gone.
func (l *redisLocker) renewLoop(h *redisLock, ttl, every time.Duration) {
	defer l.wg.Done()
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	ttlMillis := ttl.Milliseconds()
	if ttlMillis <= 0 {
		ttlMillis = 1
	}
	lastRenew := time.Now()

	for {
		select {
		case <-h.done:
			return
		case <-l.stop:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(l.ctx, every)
			res, err := eval(ctx, l.client, renewLua, renewSHA, []string{h.storeKey}, h.token, ttlMillis)
			cancel()
			if err != nil {
				// A refresh already in flight when Unlock/Close ran answers
				// after the handle was released; that is not a loss.
				if l.released(h) {
					return
				}
				// Transient failure: keep retrying while the last successful
				// refresh is still within the TTL. Past that the lease is no
				// longer provable — declare the lock lost so the critical
				// section stops even though the backend is unreachable.
				if time.Since(lastRenew) >= ttl {
					log.Warn(l.ctx, log.TagAppDef,
						"redis lock lost: renewal failed past ttl",
						log.String("lock.key", h.key), log.Err(err))
					h.markLost()
					return
				}
				continue
			}
			if res == 0 {
				if l.released(h) {
					return
				}
				// The key vanished or a new owner took over: we no longer hold
				// the lock. Fire Lost() so the critical section can bail.
				log.Warn(l.ctx, log.TagAppDef,
					"redis lock lost: key released or taken over",
					log.String("lock.key", h.key))
				h.markLost()
				return
			}
			lastRenew = time.Now()
		}
	}
}

// released reports whether the handle was unlocked or the locker closed while
// a refresh was in flight. It lets the refresh loop tell a voluntary release
// apart from an actual loss, so Unlock does not log a spurious takeover.
func (l *redisLocker) released(h *redisLock) bool {
	select {
	case <-h.done:
		return true
	default:
	}
	select {
	case <-l.stop:
		return true
	default:
	}
	return false
}

// redisLock is a currently-held lock returned by redisLocker.TryAcquire.
// key is the caller-facing key Key() reports; storeKey is the prefixed key the
// Redis commands actually use. It also carries the fencing token and a `lost`
// channel closed exactly once when the lease is lost or the handle is unlocked.
type redisLock struct {
	locker   *redisLocker
	key      string
	storeKey string
	token    string

	lost     chan struct{}
	lostOnce sync.Once

	// done is closed by Unlock to stop the renew loop without racing on the
	// public `lost` channel. It is separate from `lost` so callers observing
	// Lost() see it fire only after unlock/loss, never proactively.
	done     chan struct{}
	doneOnce sync.Once

	unlockOnce sync.Once
	unlockErr  error
}

func (h *redisLock) Key() string           { return h.key }
func (h *redisLock) Token() string         { return h.token }
func (h *redisLock) Lost() <-chan struct{} { return h.lost }

func (h *redisLock) markLost() {
	h.lostOnce.Do(func() { close(h.lost) })
	h.stopRenew()
}

func (h *redisLock) stopRenew() {
	h.doneOnce.Do(func() {
		close(h.done)
	})
}

// Unlock runs the compare-and-DEL script exactly once. It is idempotent:
// second and later calls are no-ops. It returns lock.ErrNotHeld only when
// Redis proves another token owns the key (script returned -1).
func (h *redisLock) Unlock(ctx context.Context) error {
	h.unlockOnce.Do(func() {
		// Signal the renew loop to stop before we touch Redis so it does not
		// race a fresh PEXPIRE against our DEL.
		h.stopRenew()

		res, err := eval(ctx, h.locker.client, unlockLua, unlockSHA, []string{h.storeKey}, h.token)
		if err != nil {
			h.unlockErr = err
			// Even on backend error, mark lost so Lost() consumers unblock.
			h.lostOnce.Do(func() { close(h.lost) })
			return
		}
		if res == -1 {
			h.unlockErr = lock.ErrNotHeld
		}
		h.lostOnce.Do(func() { close(h.lost) })
	})
	return h.unlockErr
}

// Ensure interface compliance at compile time.
var (
	_ lock.Locker = (*redisLocker)(nil)
	_ lock.Lock   = (*redisLock)(nil)
)
