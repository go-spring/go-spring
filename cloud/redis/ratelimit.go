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

// ratelimit.go is the family's shared rate-limit store: the ONE Redis-backed
// token-bucket provider every redis starter contributes. The algorithm lives
// here, driver-free; the store's traffic rides the family client's FULL
// governed path (see [NewRateLimitProvider]), so the redigo client gets the same
// provider.

package redis

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/stdlib/errutil"
)

// TokenBucketLimiter is the limiter-kind key a rule names to charge this store:
// the Redis backend plus the token-bucket algorithm, in one name.
const TokenBucketLimiter string = "redis:token-bucket"

// tokenBucketScript is the atomic token-bucket refill/consume, evaluated
// entirely inside Redis so concurrent replicas share one budget. State lives in
// a hash (tokens + last-refill ms); the key auto-expires once idle long enough
// to refill fully, so abandoned scopes never leak. It returns 1 when the
// requested tokens were granted, 0 otherwise.
const tokenBucketScript = `
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])
local data = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])
if tokens == nil then
  tokens = burst
  ts = now
end
local delta = math.max(0, now - ts) / 1000.0
tokens = math.min(burst, tokens + delta * rate)
local allowed = 0
if tokens >= requested then
  tokens = tokens - requested
  allowed = 1
end
redis.call('HSET', KEYS[1], 'tokens', tokens, 'ts', now)
local ttl = math.ceil(burst / rate) + 1
redis.call('EXPIRE', KEYS[1], ttl)
return allowed
`

// scriptSHA is the EVALSHA handle of [tokenBucketScript], the SHA1 hex Redis
// itself defines as a script's identity.
var scriptSHA = func() string {
	sum := sha1.Sum([]byte(tokenBucketScript))
	return hex.EncodeToString(sum[:])
}()

// LazyClient is the deferred client the store resolves on every charge. The DI
// framework's gs.Lazy[*Client] satisfies it — which is what lets the provider be
// constructed before the client whose own governance needs it — while declaring
// the two methods here keeps this package independent of the DI framework.
type LazyClient interface {
	// Get returns the client once wiring has filled the slot.
	Get() *Client
	// IsSet reports whether wiring has filled the slot yet. A charge that runs
	// before then (only the startup probe can) must say so, not guess nil.
	IsSet() bool
}

// RateLimitProvider is the driver-free half: it owns the algorithm and speaks
// only the client's out-of-band seam. It is the concrete type the
// starter-ratelimit-redis bean holds, exported as [ratelimit.Provider] at
// registration; its fields are open.
type RateLimitProvider struct {
	// Client is the lazy family client each charge resolves.
	Client LazyClient
	// Prefix is put in front of every scope's Redis key.
	Prefix string
}

var _ ratelimit.Provider = (*RateLimitProvider)(nil)

// NewRateLimitProvider returns the Redis-backed [RateLimitProvider] over the
// family client the getter returns — one token budget per scope, shared by
// every replica, in contrast to a process-local limiter, which each counter
// keeps to itself. Contribute it to the container under [TokenBucketLimiter]
// and every rule that names that kind spends one budget per scope, across
// every replica.
//
// The lazy client is the DI seam. The client's own governance needs this
// provider (the store rides the governed path), so the provider must be
// constructible before the client exists: the container hands a
// gs.Lazy[*Client], filled once wiring completes, and each charge resolves the
// client then. A nil lazy client is rejected here; a charge that sees it
// unfilled — only the startup probe can run that early — skips the charge,
// since no ledger exists yet.
//
// The store's traffic rides the client's FULL governed path — timeout,
// breaker, span, the lot: the store is a real downstream, and its health
// belongs on the plane like anyone else's. Re-entrancy is excluded
// STRUCTURALLY, not by bypassing: the rate stage marks the ctx around its
// store call, and a charge that sees the mark skips ITSELF (see
// resilience's chargeRate), so the store cannot limit its own traffic no
// matter what rules the label carries.
//
// Two limits are deliberate. The kind is token-bucket only — the atomic script
// is what makes a shared budget correct, and a window does not map onto one
// script cheaply — so a sliding-window rule is refused at apply time because
// no factory is registered for it. Queueing ([ratelimit.Policy.MaxWait]) is
// not offered either: waiting for a token would mean polling Redis, so the
// store rejects an over-limit unit immediately — keep queueing for the
// process-local limiter.
func NewRateLimitProvider(client LazyClient) (*RateLimitProvider, error) {
	if client == nil {
		return nil, errutil.Explain(nil, "redis: nil redis rate-limit lazy client")
	}
	return &RateLimitProvider{Client: client, Prefix: "ratelimit:"}, nil
}

// Algorithms reports the kinds this provider answers: the Redis backend's
// token bucket only.
func (f *RateLimitProvider) Algorithms() []string {
	return []string{TokenBucketLimiter}
}

// New binds a new handle to scope. The handle is cheap; the state stays in
// Redis.
func (f *RateLimitProvider) New(algorithm string, scope string) (ratelimit.Limiter, error) {
	if algorithm != TokenBucketLimiter {
		return nil, errutil.Explain(nil, "redis: rate-limit provider does not support %q", algorithm)
	}
	return &rateLimitLimiter{f: f, scope: scope}, nil
}

// Validate refuses the knobs this backend cannot honor. Queueing would mean
// polling Redis for a shared token, and the store rejects an over-limit charge
// immediately; warm-up is not in the atomic script, which is a plain token
// bucket. Both are rejected at document-apply time rather than silently served
// as a different budget. A window is ignored rather than refused: the script is
// a token bucket, and a window rule naming this provider was already refused
// when its counter was built.
func (f *RateLimitProvider) Validate(algorithm string, p ratelimit.Policy) error {
	if p.MaxWait > 0 {
		return errutil.Explain(nil,
			"redis: rate-limit cannot queue (rate-limit-max-wait); it rejects an over-limit charge immediately")
	}
	if p.WarmUp > 0 {
		return errutil.Explain(nil,
			"redis: rate-limit does not implement warm-up (rate-limit-warm-up-duration); the script is a plain token bucket")
	}
	return nil
}

// overLimitCacheTTL is how long a DENIED decision is served from memory
// without re-asking Redis — the shared-store arm of the ratelimit service's
// local cache: an over-limit storm hammers one key, and re-asking per call
// only adds load to the very backend under fire. Grants always go to Redis
// (they spend budget); only denials are cached, and only briefly, so a bucket
// that refills is unblocked within milliseconds.
const overLimitCacheTTL = 10 * time.Millisecond

// rateLimitLimiter charges one scope's budget to Redis. Keys are namespaced
// under "ratelimit:" so per-scope counters never collide with application
// data.
type rateLimitLimiter struct {
	f     *RateLimitProvider
	scope string
	// deniedUntil is the over-limit cache: unix-nano until which Allow
	// denies without touching Redis (see [overLimitCacheTTL]). 0 = unset.
	deniedUntil atomic.Int64
}

var _ ratelimit.Limiter = (*rateLimitLimiter)(nil)

// Close is a no-op: the budget lives in Redis and the handle owns no
// connection of its own.
func (*rateLimitLimiter) Close() error { return nil }

// Allow runs the refill/consume script for the scope: EVALSHA by default, and
// a plain EVAL (which teaches the server the script) when the server does not
// have it cached. The script consumes tokens, so it is NOT idempotent — no
// retry belongs here, and none is made.
func (l *rateLimitLimiter) Allow(ctx context.Context, policy ratelimit.Policy, n int) (bool, error) {
	if policy.RateLimit <= 0 || n <= 0 { // no budget configured
		return true, nil
	}
	// Over-limit fast path: the last denial is still warm.
	if time.Now().UnixNano() < l.deniedUntil.Load() {
		return false, nil
	}
	burst := policy.Burst
	if burst <= 0 {
		if burst = int(policy.RateLimit); burst < 1 {
			burst = 1
		}
	}
	// The lazy client is unfilled only while wiring runs, which only the startup
	// probe can reach: there is no ledger yet, so the charge is skipped — like a
	// nil limiter — rather than reported as a store failure (which DenyOnFailure
	// would turn into a boot outage).
	if !l.f.Client.IsSet() {
		return true, nil
	}
	client := l.f.Client.Get()
	key := l.f.Prefix + l.scope
	args := []any{policy.RateLimit, float64(burst), nowMilli(), n}
	reply, err := client.NewCommand("EVALSHA", append([]any{scriptSHA, 1, key}, args...)...).Result(ctx)
	if err != nil && strings.Contains(err.Error(), "NOSCRIPT") {
		reply, err = client.NewCommand("EVAL", append([]any{tokenBucketScript, 1, key}, args...)...).Result(ctx)
	}
	if err != nil {
		return false, err
	}
	granted, err := toInt64(reply)
	if err != nil {
		return false, err
	}
	if granted != 1 {
		l.deniedUntil.Store(time.Now().Add(overLimitCacheTTL).UnixNano())
		return false, nil
	}
	return true, nil
}

// nowMilli is the refill clock the script stamps state with.
func nowMilli() int64 { return time.Now().UnixMilli() }

// toInt64 converts the drivers' integer replies (both hand back int64 for a
// Lua integer; be liberal about the neighbors).
func toInt64(reply any) (int64, error) {
	switch v := reply.(type) {
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case string:
		return strconv.ParseInt(v, 10, 64)
	default:
		return 0, errutil.Explain(nil, "redis: rate-limit script replied %T, want integer", reply)
	}
}
