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

package connpool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/stdlib/testing/assert"
)

// netConn is the pool's connection type in tests: an id.
type netConn int64

// newTestPool builds a pool whose dial function counts dials and closes and
// refuses the address "down".
func newTestPool(t *testing.T, tune ...func(*PoolConfig[netConn])) (*Pool[netConn], *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var dialed, closed atomic.Int64
	pcfg := PoolConfig[netConn]{
		Dial: func(_ context.Context, addr string) (netConn, error) {
			if addr == "down" {
				dialed.Add(1)
				return 0, errors.New("refused")
			}
			return netConn(dialed.Add(1)), nil
		},
		CloseConn: func(netConn) error {
			closed.Add(1)
			return nil
		},
	}
	for _, f := range tune {
		f(&pcfg)
	}
	p, err := NewPool(pcfg)
	assert.That(t, err).Nil()
	return p, &dialed, &closed
}

func TestPoolAcquireDialAndIdleHit(t *testing.T) {
	p, dialed, _ := newTestPool(t)

	r1, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	assert.Number(t, int64(r1.conn)).Equal(1)

	r1.Release()
	r2, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	// The released connection is parked and reused: no second dial.
	assert.Number(t, dialed.Load()).Equal(1)
	assert.Number(t, r2.conn).Equal(netConn(1))
	r2.Release()

	// The snapshot carries the acquire outcomes the OTel exporter samples:
	// one dial for r1, one idle hit for r2, nothing refused or failed — and
	// the configured ceilings the water levels read against.
	s := p.Stats()
	assert.Number(t, s.Dialed).Equal(1)
	assert.Number(t, s.Hit).Equal(1)
	assert.Number(t, s.Exhausted).Equal(0)
	assert.Number(t, s.DialFailed).Equal(0)
	assert.Number(t, s.Idle).Equal(1)
	assert.Number(t, s.MaxActive).Equal(defaultMaxActive)
	assert.Number(t, s.MaxIdle).Equal(defaultMaxIdle)
}

func TestPoolMaxActiveExhaustion(t *testing.T) {
	// Exhausting the endpoint's budget is what must refuse the acquire.
	p, _, _ := newTestPool(t, func(c *PoolConfig[netConn]) { c.MaxActive = 1 })

	r1, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()

	// The wait is bounded by the round's budget, not the caller's own deadline:
	// only the former is our ceiling refusing (a caller deadline is settled as
	// an abort — see TestPoolCallerAbortWhileWaitingSlotIsNoEvidence).
	rd := &chain.Round{ConnectTimeout: 50 * time.Millisecond}
	_, err = p.Acquire(chain.WithRound(context.Background(), rd), "a")
	assert.Error(t, err).Is(ErrPoolExhausted)
	// The refusal is a LOCAL limit: no evidence against the endpoint, and the
	// sentinel still matches through the mark.
	assert.That(t, chain.IsResourceError(err)).True()

	r1.Release()
	r2, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	r2.Release()
}

// TestPoolCallerAbortWhileWaitingSlotIsNoEvidence pins the slot wait's two
// halves: a caller that walked away keeps ITS error — settlement reads it as an
// abort, not as evidence against the peer — while a budget this pool or the
// round added, with the caller still live, is our own ceiling refusing.
func TestPoolCallerAbortWhileWaitingSlotIsNoEvidence(t *testing.T) {
	p, _, _ := newTestPool(t, func(c *PoolConfig[netConn]) { c.MaxActive = 1 })
	held, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	defer held.Release()

	// The endpoint's only slot is taken, so the wait can only end at ctx.Done.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = p.Acquire(ctx, "a")
	assert.That(t, errors.Is(err, context.Canceled)).True()
	assert.That(t, chain.IsResourceError(err)).False()

	rd := &chain.Round{ConnectTimeout: 10 * time.Millisecond}
	_, err = p.Acquire(chain.WithRound(context.Background(), rd), "a")
	assert.Error(t, err).Is(ErrPoolExhausted)
	assert.That(t, chain.IsResourceError(err)).True()

	// Only the ceiling's refusal was counted; the caller's abort was not.
	assert.Number(t, p.Stats().Exhausted).Equal(1)
}

func TestPoolCloseDiscards(t *testing.T) {
	p, dialed, closed := newTestPool(t)
	r1, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()

	// A discarded connection is closed, not parked: the next acquire dials.
	r1.Close()
	assert.Number(t, closed.Load()).Equal(1)
	r2, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	assert.Number(t, dialed.Load()).Equal(2)
	r2.Release()

	// Closing the pool closes parked idles and refuses later acquires.
	assert.That(t, p.Close()).Nil()
	assert.That(t, p.Close()).Nil() // idempotent
	_, err = p.Acquire(context.Background(), "a")
	assert.Error(t, err).Is(ErrPoolClosed)
}

func TestPoolDialFailureIsConnectMarked(t *testing.T) {
	// A dial failure surfaces as a ConnectError-marked error — the chain's
	// settlement reads it as connect evidence — and the pool does not walk to
	// another endpoint: addressing is the chain's, not the pool's.
	p, _, _ := newTestPool(t)

	_, err := p.Acquire(context.Background(), "down")
	assert.That(t, err != nil).True()
	assert.That(t, chain.IsConnectError(err)).True()
}

// TestPoolCallerAbortDuringDialIsNoEvidence pins a dial cut off by the
// CALLER's context: it is not connect evidence (the peer was never given a
// chance to refuse) and not a local limit either.
func TestPoolCallerAbortDuringDialIsNoEvidence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	p, err := NewPool(PoolConfig[netConn]{
		Dial: func(dctx context.Context, _ string) (netConn, error) {
			close(started)
			<-dctx.Done()
			return 0, dctx.Err()
		},
		CloseConn: func(netConn) error { return nil },
	})
	assert.That(t, err).Nil()

	go func() {
		<-started
		cancel()
	}()
	_, err = p.Acquire(ctx, "a")
	assert.That(t, err != nil).True()
	assert.That(t, chain.IsConnectError(err)).False()
	assert.That(t, chain.IsResourceError(err)).False()
	assert.That(t, errors.Is(err, context.Canceled)).True()
}

// TestPoolDialBudgetIsConnectEvidence pins the other side: a budget the ROUND
// added expiring is a connect failure, never a caller abort.
func TestPoolDialBudgetIsConnectEvidence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, err := NewPool(PoolConfig[netConn]{
			Dial: func(ctx context.Context, _ string) (netConn, error) {
				<-ctx.Done()
				return 0, ctx.Err()
			},
			CloseConn: func(netConn) error { return nil },
		})
		assert.That(t, err).Nil()

		rd := &chain.Round{ConnectTimeout: time.Second}
		_, err = p.Acquire(chain.WithRound(context.Background(), rd), "a")
		assert.That(t, err != nil).True()
		assert.That(t, chain.IsConnectError(err)).True()
	})
}

func TestPoolIdleExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int64
		p, err := NewPool(PoolConfig[netConn]{
			Dial:        func(context.Context, string) (netConn, error) { return 1, nil },
			CloseConn:   func(netConn) error { closed.Add(1); return nil },
			IdleTimeout: time.Second,
		})
		assert.That(t, err).Nil()

		r, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		r.Release()
		assert.Number(t, closed.Load()).Equal(0)

		time.Sleep(2 * time.Second)
		r2, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		// The parked connection expired: the acquire closed it and dialed a
		// fresh one.
		assert.Number(t, closed.Load()).Equal(1)
		r2.Release()
	})
}

// TestPoolReapsEmptyEndpoint pins the sub-pool's lifetime to its connections:
// an endpoint with no slot held and nothing parked costs nothing, so discovery
// churn neither grows the map nor hands a re-created sub-pool a stale budget.
// TestPoolMaxLifetimeRetiresParkedConnection pins the cap's meaning: TOTAL age,
// not idle age. A connection parked well within the idle timeout is still
// retired once it is older than the lifetime, so a restart, failover or
// discovery update cannot leave it serving indefinitely.
func TestPoolMaxLifetimeRetiresParkedConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dialed, closed atomic.Int64
		p, err := NewPool(PoolConfig[netConn]{
			Dial: func(context.Context, string) (netConn, error) {
				return netConn(dialed.Add(1)), nil
			},
			CloseConn:   func(netConn) error { closed.Add(1); return nil },
			IdleTimeout: time.Hour,   // not the reason for the retirement
			MaxLifetime: time.Second, // the cap is on total age
		})
		assert.That(t, err).Nil()

		r, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		r.Release()

		time.Sleep(2 * time.Second)
		r2, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		// Too old to reuse although it sat idle far shorter than the idle
		// timeout: closed on reuse, and a fresh connection dialed.
		assert.Number(t, closed.Load()).Equal(1)
		assert.Number(t, dialed.Load()).Equal(2)
		r2.Release()
	})
}

// TestPoolMaxLifetimeRetiresBusyConnection pins the other half: a connection
// held across its lifetime is never truncated mid-use, but it is not parked
// either — release sees the over-age connection and closes it.
func TestPoolMaxLifetimeRetiresBusyConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int64
		p, err := NewPool(PoolConfig[netConn]{
			Dial:        func(context.Context, string) (netConn, error) { return 1, nil },
			CloseConn:   func(netConn) error { closed.Add(1); return nil },
			MaxLifetime: time.Second,
		})
		assert.That(t, err).Nil()

		r, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		time.Sleep(2 * time.Second) // held in use past its lifetime
		r.Release()

		assert.Number(t, closed.Load()).Equal(1) // closed, not parked
		assert.Number(t, p.Stats().Idle).Equal(0)
	})
}

// TestPoolReleaseClosesWhenStackFull pins the release of a connection the idle
// stack cannot hold: it is closed AND its slot returned.
func TestPoolReleaseClosesWhenStackFull(t *testing.T) {
	p, _, closed := newTestPool(t, func(c *PoolConfig[netConn]) { c.MaxIdle = 1 })
	r1, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	r2, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()

	r1.Release() // parked
	r2.Release() // stack full: closed, not silently stranded

	assert.Number(t, closed.Load()).Equal(1)
	assert.Number(t, p.Stats().Active).Equal(0) // both slots returned
	assert.Number(t, p.Stats().Idle).Equal(1)
}

// TestPoolValidatesStaleIdleConnections pins the borrow-time check: a young
// connection is trusted, an idle one is validated, and a failed validation
// discards it and dials fresh instead of failing the caller's command.
func TestPoolValidatesStaleIdleConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dialed, closed, validated atomic.Int64
		var stale atomic.Bool
		p, err := NewPool(PoolConfig[netConn]{
			Dial: func(context.Context, string) (netConn, error) {
				return netConn(dialed.Add(1)), nil
			},
			CloseConn: func(netConn) error { closed.Add(1); return nil },
			Validate: func(context.Context, netConn) error {
				validated.Add(1)
				if stale.Load() {
					return errors.New("closed by the server")
				}
				return nil
			},
			ValidateAfter: time.Second,
			IdleTimeout:   time.Hour,
		})
		assert.That(t, err).Nil()

		r, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		r.Release()

		// Young: reused without a validation round-trip.
		r2, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		assert.Number(t, validated.Load()).Equal(0)
		r2.Release()

		time.Sleep(2 * time.Second)
		// Stale but healthy: validated, then reused.
		r3, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		assert.Number(t, validated.Load()).Equal(1)
		assert.Number(t, dialed.Load()).Equal(1)
		r3.Release()

		time.Sleep(2 * time.Second)
		stale.Store(true)
		r4, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		// The dead connection was discarded; a fresh one was dialed.
		assert.Number(t, validated.Load()).Equal(2)
		assert.Number(t, closed.Load()).Equal(1)
		assert.Number(t, dialed.Load()).Equal(2)
		r4.Release()
	})
}

func TestPoolReapsEmptyEndpoint(t *testing.T) {
	p, dialed, _ := newTestPool(t)
	r, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	assert.Number(t, p.Stats().Endpoints).Equal(1)

	// Discarding the only connection leaves the endpoint empty: its sub-pool
	// is forgotten with it.
	r.Close()
	assert.Number(t, p.Stats().Endpoints).Equal(0)

	r2, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	assert.Number(t, dialed.Load()).Equal(2) // the sub-pool started empty
	r2.Release()
}

// TestPoolSweepsEndpointsNoLongerVisited pins the pool-wide sweep: idle
// connections at an endpoint no acquire visits are reclaimed by the next
// acquire's sweep within a couple of idle timeouts, not held until Close.
func TestPoolSweepsEndpointsNoLongerVisited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int64
		p, err := NewPool(PoolConfig[netConn]{
			Dial:        func(context.Context, string) (netConn, error) { return 1, nil },
			CloseConn:   func(netConn) error { closed.Add(1); return nil },
			IdleTimeout: time.Second,
		})
		assert.That(t, err).Nil()

		r, err := p.Acquire(context.Background(), "old")
		assert.That(t, err).Nil()
		r.Release()

		time.Sleep(2 * time.Second)
		r2, err := p.Acquire(context.Background(), "new")
		assert.That(t, err).Nil()

		// "old" was drained and forgotten; "new" is the only endpoint left.
		assert.Number(t, closed.Load()).Equal(1)
		assert.Number(t, p.Stats().Endpoints).Equal(1)
		assert.Number(t, p.Stats().Idle).Equal(0)
		r2.Release()
	})
}

// TestPoolConcurrentAcquireChurn drives acquires against a rotating address
// set so the reaper races the acquire path under -race: discarded connections
// leave no sub-pool behind, and no acquire is stranded by a reap.
func TestPoolConcurrentAcquireChurn(t *testing.T) {
	p, dialed, closed := newTestPool(t)

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range 200 {
				addr := fmt.Sprintf("ep-%d", (g+i)%4)
				r, err := p.Acquire(context.Background(), addr)
				if err != nil {
					t.Error(err)
					return
				}
				r.Close()
			}
		}(g)
	}
	wg.Wait()

	// Every dialed connection was closed exactly once — nothing stranded in a
	// forgotten sub-pool — and no endpoint outlives its connections.
	assert.Number(t, dialed.Load()).Equal(closed.Load())
	assert.Number(t, p.Stats().Endpoints).Equal(0)
}

// TestPoolExpiryClosesOutsideLock pins the lock discipline of idle expiry: the
// expired connection is closed after the pool lock is released, so a slow close
// (a TLS close_notify writes with a 5s deadline) cannot stall acquires to OTHER
// endpoints. White-box: the parked entry is aged in place, so the sweep's
// once-per-timeout throttle stays out of the way and popIdle is the closer.
func TestPoolExpiryClosesOutsideLock(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	var closes atomic.Int64
	p, err := NewPool(PoolConfig[netConn]{
		Dial: func(context.Context, string) (netConn, error) { return 1, nil },
		CloseConn: func(netConn) error {
			// Only the first close — the expired connection's — is slow; the
			// later ones (discarded dials) return at once.
			if closes.Add(1) == 1 {
				close(started)
				<-release
			}
			return nil
		},
		IdleTimeout: time.Hour,
	})
	assert.That(t, err).Nil()

	r, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	r.Release()
	p.mu.Lock()
	p.subs["a"].idle[0].idledAt = time.Now().Add(-2 * time.Hour)
	p.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		ra, err := p.Acquire(context.Background(), "a")
		assert.That(t, err).Nil()
		ra.Close()
	}()
	<-started // the expired connection's close is in progress, outside the lock

	// Another endpoint is served while that close is stuck: closing under the
	// lock would have made this wait for it.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rb, err := p.Acquire(ctx, "b")
	assert.That(t, err).Nil()
	rb.Close()

	close(release)
	<-done
}

// TestPoolCloseDoesNotBlockRefusal pins the same discipline at teardown: the
// pool is marked closed before any connection is closed, so a concurrent
// Acquire fails fast instead of queueing behind a slow close.
func TestPoolCloseDoesNotBlockRefusal(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	p, err := NewPool(PoolConfig[netConn]{
		Dial:      func(context.Context, string) (netConn, error) { return 1, nil },
		CloseConn: func(netConn) error { close(started); <-release; return nil },
	})
	assert.That(t, err).Nil()

	r, err := p.Acquire(context.Background(), "a")
	assert.That(t, err).Nil()
	r.Release() // one parked connection for Close to close

	done := make(chan struct{})
	go func() { defer close(done); assert.That(t, p.Close()).Nil() }()
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = p.Acquire(ctx, "a")
	assert.Error(t, err).Is(ErrPoolClosed)

	close(release)
	<-done
}

func TestPoolPerEndpointIsolation(t *testing.T) {
	// Each endpoint keeps its own MaxActive budget: holding one connection to
	// "a" does not consume "b"'s slot.
	p, err := NewPool(PoolConfig[netConn]{
		Dial:      func(_ context.Context, addr string) (netConn, error) { return 1, nil },
		CloseConn: func(netConn) error { return nil },
		MaxActive: 1,
	})
	assert.That(t, err).Nil()

	for _, addr := range []string{"a", "b"} {
		r, err := p.Acquire(context.Background(), addr)
		assert.That(t, err).Nil()
		defer r.Release()
	}

	// Both endpoints' budgets are spent: another acquire is refused as a
	// local exhaustion, never as an endpoint failure. The round's budget is
	// what bounds the wait — a caller deadline would read as an abort.
	rd := &chain.Round{ConnectTimeout: 50 * time.Millisecond}
	_, err = p.Acquire(chain.WithRound(context.Background(), rd), "a")
	assert.Error(t, err).Is(ErrPoolExhausted)
}

func TestDialAddrContextRoundTrip(t *testing.T) {
	ctx := WithDialAddr(context.Background(), "10.0.0.1:6379")
	addr, ok := DialAddrFrom(ctx)
	assert.That(t, ok).True()
	assert.That(t, addr).Equal("10.0.0.1:6379")

	_, ok = DialAddrFrom(context.Background())
	assert.That(t, ok).False()
}

// TestPoolAcquireHonorsConnectBudget pins the budget's effect at the pool: the
// staged governance budget bounds the whole establishment — an endpoint that
// never answers is refused at the budget, with the pool adding no timeout of
// its own.
func TestPoolAcquireHonorsConnectBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, err := NewPool(PoolConfig[netConn]{
			Dial: func(ctx context.Context, _ string) (netConn, error) {
				<-ctx.Done() // blackhole: never answers, dies only by deadline
				return 0, ctx.Err()
			},
			CloseConn: func(netConn) error { return nil },
		})
		assert.That(t, err).Nil()

		start := time.Now()
		rd := &chain.Round{ConnectTimeout: 200 * time.Millisecond}
		_, err = p.Acquire(chain.WithRound(context.Background(), rd), "a")
		assert.That(t, err != nil).True()
		assert.That(t, time.Since(start) < time.Second).True() // refused at the round's budget
	})
}
