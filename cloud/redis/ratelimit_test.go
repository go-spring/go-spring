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

package redis

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// testProp is the traffic convention these tests run under.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// stubTerm records the governed calls (command word and args) and answers with
// the canned script reply; the other seams are irrelevant to the rate-limit
// tests. err, when set, is the next call's command error and clears itself —
// enough to exercise the EVALSHA → EVAL fallback.
type stubTerm struct {
	calls int
	reply int64
	cmd   string
	args  []any
	err   error
}

func (s *stubTerm) Do(_ context.Context, _ string, b *CmdBase) error {
	s.calls++
	s.cmd, s.args = b.Cmd(), b.Args()
	if s.err != nil {
		err := s.err
		s.err = nil
		b.SetResult(nil, err)
		return err
	}
	b.SetResult(s.reply, nil)
	return nil
}
func (*stubTerm) Batch(_ context.Context, _ string, _ []*CmdBase) error { panic("unused") }
func (*stubTerm) Close() error                                          { return nil }
func (*stubTerm) Stats() connpool.PoolStats                             { return connpool.PoolStats{} }

// lazyClient is a filled [LazyClient] for tests.
type lazyClient struct{ c *Client }

func (s lazyClient) Get() *Client { return s.c }
func (s lazyClient) IsSet() bool  { return s.c != nil }

// TestOverLimitCacheServesDenialsFromMemory pins the over-limit cache: once
// the store denies, denials within [overLimitCacheTTL] cost no Redis call,
// while a grant (a spend) always reaches the store.
func TestOverLimitCacheServesDenialsFromMemory(t *testing.T) {
	stub := &stubTerm{reply: 0} // the script denies
	c := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, stub)
	p, err := NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatal(err)
	}
	lim, err := p.New(TokenBucketLimiter, "cache")
	if err != nil {
		t.Fatal(err)
	}
	pol := ratelimit.Policy{RateLimit: 1, Burst: 1}

	for range 3 {
		ok, aerr := lim.Allow(context.Background(), pol, 1)
		assert.Error(t, aerr).Nil()
		assert.That(t, ok).False()
	}
	// The first denial asked the store; the next two were served warm.
	assert.Number(t, stub.calls).Equal(1)

	stub.reply = 1 // the store would now grant...
	ok, _ := lim.Allow(context.Background(), pol, 1)
	assert.That(t, ok).False() // ...but the warm denial still stands
	assert.Number(t, stub.calls).Equal(1)
}

// TestValidateRefusesQueueing pins the capability check: the atomic script is a
// token bucket and cannot wait, so a policy that asks to queue is rejected at
// document-apply time instead of being silently served as an immediate reject.
func TestValidateRefusesQueueing(t *testing.T) {
	stub := &stubTerm{reply: 1}
	c := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, stub)
	p, err := NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, p.Validate(TokenBucketLimiter, ratelimit.Policy{RateLimit: 1})).Nil()
	assert.Error(t, p.Validate(TokenBucketLimiter, ratelimit.Policy{RateLimit: 1, MaxWait: time.Second})).NotNil()
	assert.Error(t, p.Validate(TokenBucketLimiter, ratelimit.Policy{RateLimit: 1, WarmUp: time.Second})).NotNil()
}

// TestAllowBypassesStoreWithoutBudget pins the two pass-through arms: a policy
// with no budget and a non-positive charge never reach Redis at all.
func TestAllowBypassesStoreWithoutBudget(t *testing.T) {
	stub := &stubTerm{reply: 1}
	c := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, stub)
	p, err := NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatal(err)
	}
	lim, err := p.New(TokenBucketLimiter, "api")
	if err != nil {
		t.Fatal(err)
	}

	ok, err := lim.Allow(context.Background(), ratelimit.Policy{RateLimit: 0}, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	ok, err = lim.Allow(context.Background(), ratelimit.Policy{RateLimit: 10}, 0)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	assert.Number(t, stub.calls).Equal(0)
}

// TestAllowSendsScriptForTheScope pins what this store sends: the EVALSHA
// script for the scope's namespaced key, with the policy's rate, the derived
// burst, the refill clock and the requested tokens.
func TestAllowSendsScriptForTheScope(t *testing.T) {
	stub := &stubTerm{reply: 1}
	c := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, stub)
	p, err := NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatal(err)
	}
	lim, err := p.New(TokenBucketLimiter, "api")
	if err != nil {
		t.Fatal(err)
	}

	ok, err := lim.Allow(context.Background(), ratelimit.Policy{RateLimit: 2, Burst: 4}, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	assert.Number(t, stub.calls).Equal(1)
	assert.String(t, stub.cmd).Equal("EVALSHA")
	if len(stub.args) != 7 {
		t.Fatalf("args = %v, want 7 words (sha, numkeys, key, rate, burst, now, n)", stub.args)
	}
	assert.String(t, stub.args[0].(string)).Equal(scriptSHA)
	assert.Number(t, stub.args[1].(int)).Equal(1) // one key
	assert.String(t, stub.args[2].(string)).Equal("ratelimit:api")
	assert.Number(t, stub.args[3].(float64)).Equal(2) // rate
	assert.Number(t, stub.args[4].(float64)).Equal(4) // burst
	if _, isInt := stub.args[5].(int64); !isInt {
		t.Fatalf("the refill clock = %T, want int64 ms", stub.args[5])
	}
	assert.Number(t, stub.args[6].(int)).Equal(1) // requested tokens
}

// TestAllowFallsBackToEvalWhenScriptIsMissing pins the cold-cache path: an
// EVALSHA answering NOSCRIPT re-issues the same charge as EVAL, so the first
// charge on a fresh server still lands.
func TestAllowFallsBackToEvalWhenScriptIsMissing(t *testing.T) {
	stub := &stubTerm{reply: 1, err: errors.New("NOSCRIPT No matching script. Please use EVAL.")}
	c := NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, stub)
	p, err := NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatal(err)
	}
	lim, err := p.New(TokenBucketLimiter, "api")
	if err != nil {
		t.Fatal(err)
	}

	ok, err := lim.Allow(context.Background(), ratelimit.Policy{RateLimit: 2, Burst: 4}, 1)
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	assert.Number(t, stub.calls).Equal(2)
	assert.String(t, stub.cmd).Equal("EVAL")
	assert.String(t, stub.args[0].(string)).Equal(tokenBucketScript)
	assert.String(t, stub.args[2].(string)).Equal("ratelimit:api")
}

// settableProvider is a test shim holding the real provider until the client
// it rides exists — the factory is fixed at construction, the store is not.
type settableProvider struct {
	p     ratelimit.Provider
	kinds []string
}

func (s *settableProvider) Algorithms() []string { return s.kinds }
func (s *settableProvider) New(algorithm, scope string) (ratelimit.Limiter, error) {
	return s.p.New(algorithm, scope)
}

func (s *settableProvider) Validate(algorithm string, p ratelimit.Policy) error {
	return s.p.Validate(algorithm, p)
}

// TestStoreDoesNotLimitItself pins the re-entrancy exclusion: the store rides
// the client's FULL governed path, and that client's own label carries a
// rate rule. Without the limiting mark (see resilience's chargeRate) the
// store's call would charge the very limiter issuing it — infinite
// recursion. With it, the store's charge beneath a charge skips itself and
// the call settles.
func TestStoreDoesNotLimitItself(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	// The self-loop needs ONE client that both carries the rule and backs
	// the store; the factory is fixed at construction, so a settable
	// provider breaks the wiring cycle the way DI order does in production.
	late := &settableProvider{kinds: []string{TokenBucketLimiter}}
	fact, err = ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider(), late})
	if err != nil {
		t.Fatal(err)
	}
	m, err = resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}

	stub := &stubTerm{reply: 1} // the script grants
	c := NewClient(&outbound.Runtime{
		Resilience:  m,
		ClientFault: clientfault.NewManager(),
		Traffic:     testProp,
	}, ClientConfig{System: "redis", Service: "redis:test"}, stub)
	p, err := NewRateLimitProvider(lazyClient{c})
	if err != nil {
		t.Fatal(err)
	}
	late.p = p // the label's limiter now IS this store
	aerr2 := m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "redis:test",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy:      ratelimit.Policy{Limiter: TokenBucketLimiter, RateLimit: 1, Burst: 1},
		}},
	}}})
	if aerr2 != nil {
		t.Fatalf("apply: %v", aerr2)
	}

	lim, err := p.New(TokenBucketLimiter, "self")
	if err != nil {
		t.Fatal(err)
	}

	ok, aerr := lim.Allow(context.Background(), ratelimit.Policy{RateLimit: 1, Burst: 1}, 1)
	assert.Error(t, aerr).Nil()
	assert.That(t, ok).True()
	// The store's own governed call ran (its charge skipped itself); nothing
	// recursed.
	assert.Number(t, stub.calls).Equal(2)
}
