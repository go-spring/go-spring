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
	"errors"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// TestKeyIsCallerFacing proves Key() reports the key the caller passed, not the
// prefixed key the Redis commands use: the prefix is a backend detail every
// Locker in the family hides.
func TestKeyIsCallerFacing(t *testing.T) {
	h := &redisLock{key: "jobs", storeKey: "lock/jobs"}
	assert.String(t, h.Key()).Equal("jobs")
}

// scriptTerminal answers each command from a scripted sequence so the renewal
// loop's decisions can be driven without a Redis server: errs[i] is returned
// on the i-th call, otherwise replies[i] is the integer reply (the last entry
// repeats). A nil errs entry means "no error on this call".
type scriptTerminal struct {
	mu        sync.Mutex
	errs      []error
	alwaysErr error // returned for every call once errs is exhausted
	replies   []int64
	calls     int
}

func (t *scriptTerminal) Do(_ context.Context, _ string, b *gredis.CmdBase) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := t.calls
	t.calls++
	if i < len(t.errs) && t.errs[i] != nil {
		return t.errs[i]
	}
	if t.alwaysErr != nil {
		return t.alwaysErr
	}
	var reply int64 = 1
	if len(t.replies) > 0 {
		reply = t.replies[min(i, len(t.replies)-1)]
	}
	b.SetResult(reply, nil)
	return nil
}

func (*scriptTerminal) Batch(context.Context, string, []*gredis.CmdBase) error { return nil }
func (*scriptTerminal) Close() error                                           { return nil }
func (*scriptTerminal) Stats() connpool.PoolStats                              { return connpool.PoolStats{} }

func (t *scriptTerminal) Calls() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.calls
}

// lockTestRuntime is the minimal governance runtime the family client derives
// its executor from — the same shape cloud/redis uses in its own tests.
func lockTestRuntime() *outbound.Runtime {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		panic(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		panic(err)
	}
	return &outbound.Runtime{
		Resilience:  res,
		ClientFault: clientfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
}

// newRenewFixture wires a bare locker and handle and starts the renewal loop,
// the way TryAcquire does after a successful SET.
func newRenewFixture(t *testing.T, term gredis.Terminal, ttl, every time.Duration) (*redisLocker, *redisLock) {
	t.Helper()
	l := &redisLocker{
		client: gredis.NewClient(lockTestRuntime(),
			gredis.ClientConfig{System: "redis", Service: "redis:lock-test"}, term),
		ctx:  context.Background(),
		stop: make(chan struct{}),
	}
	h := &redisLock{
		locker:   l,
		key:      "job",
		storeKey: "app:job",
		token:    "tok",
		lost:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	l.wg.Add(1)
	go l.renewLoop(h, ttl, every)
	t.Cleanup(func() {
		h.stopRenew()
		_ = l.Close()
	})
	return l, h
}

func assertLostWithin(t *testing.T, h *redisLock, within time.Duration) {
	t.Helper()
	select {
	case <-h.Lost():
	case <-time.After(within):
		t.Fatalf("Lost() did not fire within %v", within)
	}
}

// TestValidateConfigRejectsRenewNotShorterThanTTL pins the constructor
// boundary: a positive renew interval at or beyond the lease would only fire
// after the lease already expired.
func TestValidateConfigRejectsRenewNotShorterThanTTL(t *testing.T) {
	tests := []struct {
		name      string
		c         Config
		wantError bool
	}{
		{"default renew (TTL/3)", Config{TTL: 30 * time.Second}, false},
		{"disabled renew", Config{TTL: 30 * time.Second, RenewInterval: -1}, false},
		{"shorter than ttl", Config{TTL: 30 * time.Second, RenewInterval: 10 * time.Second}, false},
		{"equal to ttl", Config{TTL: 30 * time.Second, RenewInterval: 30 * time.Second}, true},
		{"longer than ttl", Config{TTL: 30 * time.Second, RenewInterval: 60 * time.Second}, true},
		{"ttl defaults to package value", Config{RenewInterval: 31 * time.Second}, true},
		{"shown against default ttl", Config{RenewInterval: 10 * time.Second}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateConfig(tt.c)
			if tt.wantError && err == nil {
				t.Fatal("validateConfig accepted renew-interval >= ttl")
			}
			if !tt.wantError && err != nil {
				t.Fatalf("validateConfig rejected a legal config: %v", err)
			}
		})
	}
}

// TestRenewLoopKeepsLeaseWhileRefreshesSucceed pins the happy path: a 1 reply
// extends the lease and never fires Lost.
func TestRenewLoopKeepsLeaseWhileRefreshesSucceed(t *testing.T) {
	term := &scriptTerminal{replies: []int64{1}}
	_, h := newRenewFixture(t, term, 200*time.Millisecond, 5*time.Millisecond)

	time.Sleep(50 * time.Millisecond) // several ticks
	if got := term.Calls(); got < 3 {
		t.Fatalf("renewal ran %d times, want >= 3", got)
	}
	select {
	case <-h.Lost():
		t.Fatal("Lost() fired while renewals kept succeeding")
	default:
	}
}

// TestRenewLoopDeclaresLostOnTakeover pins that a 0 reply — the key vanished
// or another token owns it — immediately stops the loop and fires Lost.
func TestRenewLoopDeclaresLostOnTakeover(t *testing.T) {
	term := &scriptTerminal{replies: []int64{0}}
	_, h := newRenewFixture(t, term, time.Second, 5*time.Millisecond)

	assertLostWithin(t, h, 500*time.Millisecond)
}

// TestRenewLoopDeclaresLostWhenBackendUnreachablePastTTL pins the case a
// reachable Redis cannot report on: refreshes keep erroring, and once the last
// successful refresh is older than the TTL the lease is no longer provable, so
// Lost must fire even though the backend never answered "0".
func TestRenewLoopDeclaresLostWhenBackendUnreachablePastTTL(t *testing.T) {
	unreachable := errors.New("dial tcp: connection refused")
	term := &scriptTerminal{alwaysErr: unreachable}
	_, h := newRenewFixture(t, term, 60*time.Millisecond, 5*time.Millisecond)

	assertLostWithin(t, h, 2*time.Second)
}

// TestRenewLoopToleratesTransientFailuresWithinTTL pins that failures shorter
// than the TTL are retried and do not fire Lost once a refresh succeeds again.
func TestRenewLoopToleratesTransientFailuresWithinTTL(t *testing.T) {
	timeout := errors.New("i/o timeout")
	term := &scriptTerminal{
		errs:    []error{timeout, timeout, timeout},
		replies: []int64{1},
	}
	_, h := newRenewFixture(t, term, 500*time.Millisecond, 5*time.Millisecond)

	time.Sleep(60 * time.Millisecond) // past the scripted failures, well within TTL
	select {
	case <-h.Lost():
		t.Fatal("Lost() fired after transient failures that recovered within TTL")
	default:
	}
}
