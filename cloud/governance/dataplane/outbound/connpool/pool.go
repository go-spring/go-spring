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
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/stdlib/errutil"
)

// ErrPoolExhausted is the pool's verdict that no connection could be acquired
// in bounds: the endpoint's MaxActive slots are in use and the acquire
// outlived its budget (the caller's context, which a governed round always
// bounds). It
// is a LOCAL condition — the endpoint is not to blame — so the chain settles
// it as no evidence against the peer, never as a downstream failure.
var ErrPoolExhausted = errors.New("connpool: pool exhausted")

// ErrPoolClosed is the pool's refusal to acquire after [Pool.Close]. Closing
// is a lifecycle fact, not a health signal: it is never settled.
var ErrPoolClosed = errors.New("connpool: pool closed")

// PoolConfig configures a [Pool]. C is the connection type the pool hands
// out; the dial and close functions are the only protocol the pool knows.
type PoolConfig[C any] struct {
	// Dial opens one connection to addr. It runs under the caller's context
	// — under a governed round that context already carries the connect
	// budget — and the connection it returns must be usable by CloseConn.
	// Required.
	Dial func(ctx context.Context, addr string) (C, error)

	// CloseConn releases one connection. Required — the pool cannot know how
	// a protocol's connection closes.
	CloseConn func(C) error

	// MaxActive is the concurrent-connection ceiling PER ENDPOINT. 0 adopts
	// the default (8).
	MaxActive int

	// MaxIdle is the idle-connection ceiling per endpoint. 0 adopts the
	// default (2).
	MaxIdle int

	// IdleTimeout is how long an idle connection survives before a sweep
	// closes it. 0 adopts the default (5m). Sweeping is lazy — no background
	// goroutine — so an unused pool costs nothing, but it is pool-wide: an
	// Acquire visits every endpoint's idle stack (throttled to once per
	// IdleTimeout), so an endpoint discovery stopped handing out drains too
	// rather than waiting forever for an Acquire that never comes.
	IdleTimeout time.Duration

	// Validate checks one parked connection before reuse. nil disables
	// validation. It runs on the borrow path with the acquire's context, so the
	// round's connect budget bounds the check too — this is the pool's
	// testOnBorrow: a server that closed an idle client (Redis `timeout`) is
	// detected here instead of failing the caller's first command.
	Validate func(ctx context.Context, conn C) error

	// ValidateAfter is the idle age past which Validate runs on borrow — the
	// no-goroutine analogue of Lettuce's validate-after-inactivity. 0 adopts
	// the default (1s); a younger connection is trusted as-is.
	ValidateAfter time.Duration

	// MaxLifetime caps a connection's TOTAL age, not how long it has sat idle:
	// a connection under constant load is rotated too, so a restart, failover
	// or discovery drift cannot leave a stale connection serving indefinitely.
	// It is enforced on release (an over-age connection is closed instead of
	// parked) and on reuse. 0 disables the cap.
	MaxLifetime time.Duration
}

// Pool-level defaults.
const (
	defaultMaxActive     = 8
	defaultMaxIdle       = 2
	defaultIdleTimeout   = 5 * time.Minute
	defaultValidateAfter = time.Second
)

// idleConn is one parked connection with the moment it went idle and the
// moment it was dialed — the two ages [Pool.expired] judges.
type idleConn[C any] struct {
	conn    C
	idledAt time.Time
	bornAt  time.Time
}

// endpointPool is one endpoint's slice of the pool: the MaxActive semaphore
// and the idle stack (LIFO, so the most recently parked connection is the
// first reused).
type endpointPool[C any] struct {
	sem  chan struct{}
	idle []idleConn[C]

	// pending counts acquires that obtained this sub-pool but have not yet
	// taken a slot (or given up). It is what keeps a reap from deleting a
	// sub-pool a concurrent acquire already holds: a token sent to a deleted
	// sub-pool would strand its connection outside Stats and reuse for good.
	pending int
}

// Pool is the connection-holding layer for a client with no vendor pool of
// its own: it keeps idle connections per endpoint and bounds concurrency per
// endpoint. Addressing is NOT its business — the chain's addressing stage
// picks the endpoint and hands its address to [Pool.Acquire], so a retry
// re-picks and a failing peer is excluded by the picker, not walked to here.
//
// The pool owns connections and nothing else. Health stays in the balancer's
// tracker, protection stays wherever the composition root put it — this
// layer's only vocabulary is acquire, dial, park, close. A dial failure is
// marked [chain.ConnectError] so the chain's round settlement reads it as the
// strong evidence it is; the pool never settles anything itself.
type Pool[C any] struct {
	dial      func(ctx context.Context, addr string) (C, error)
	closeConn func(C) error

	maxActive     int
	maxIdle       int
	idleTimeout   time.Duration
	maxLifetime   time.Duration
	validate      func(ctx context.Context, conn C) error
	validateAfter time.Duration

	// acquire outcomes, cumulative: the counters [Pool.Stats] reports and
	// the OTel exporter samples. Atomics, not mutex-guarded: the acquire path
	// runs outside the pool lock.
	hit, dialed, exhausted, dialFailed atomic.Uint64

	mu        sync.Mutex
	subs      map[string]*endpointPool[C]
	idleCnt   int
	lastSweep time.Time
	closed    bool
}

// NewPool builds a [Pool] from cfg, applying the defaults. The dial and close
// functions are required.
func NewPool[C any](cfg PoolConfig[C]) (*Pool[C], error) {
	if cfg.Dial == nil || cfg.CloseConn == nil {
		return nil, errutil.Explain(nil, "connpool: pool requires non-nil dial and close functions")
	}
	normalize := func(v, def int) int {
		if v <= 0 {
			return def
		}
		return v
	}
	p := &Pool[C]{
		dial:          cfg.Dial,
		closeConn:     cfg.CloseConn,
		maxActive:     normalize(cfg.MaxActive, defaultMaxActive),
		maxIdle:       normalize(cfg.MaxIdle, defaultMaxIdle),
		idleTimeout:   cfg.IdleTimeout,
		maxLifetime:   cfg.MaxLifetime,
		validate:      cfg.Validate,
		validateAfter: cfg.ValidateAfter,
		subs:          map[string]*endpointPool[C]{},
	}
	if p.idleTimeout <= 0 {
		p.idleTimeout = defaultIdleTimeout
	}
	if p.validate != nil && p.validateAfter <= 0 {
		p.validateAfter = defaultValidateAfter
	}
	return p, nil
}

// dialAddrKey is the context key a command path uses to tell its vendor
// driver's dial hook which address the chain's addressing stage picked.
type dialAddrKey struct{}

// WithDialAddr returns a context carrying addr for the dial hook to read (see
// [DialAddrFrom]). It is the seam between a chain that picked a peer and a
// driver that dials deep inside its own call stack — the vendor pool between
// them would otherwise choose an address of its own.
func WithDialAddr(ctx context.Context, addr string) context.Context {
	return context.WithValue(ctx, dialAddrKey{}, addr)
}

// DialAddrFrom reads the address [WithDialAddr] staged, reporting whether one
// was staged at all. A dial hook that finds none dials on its own — the call
// did not run under a chain that addresses (a warm-up dial, a plain client).
func DialAddrFrom(ctx context.Context) (string, bool) {
	addr, ok := ctx.Value(dialAddrKey{}).(string)
	return addr, ok
}

// ConnRef is one acquired connection. The holder returns it with
// [ConnRef.Release] (park it for reuse) or discards it with [ConnRef.Close].
// Both are idempotent; the first call wins.
type ConnRef[C any] struct {
	pool   *Pool[C]
	ep     *endpointPool[C]
	addr   string
	conn   C
	bornAt time.Time
	done   bool
}

// Acquire returns one usable connection to addr — the endpoint the chain's
// addressing stage picked for this round: an idle one when the endpoint has
// one parked, a freshly dialed one otherwise, waiting for an endpoint slot
// bounded by the caller's context.
//
// The returned error is one of: [ErrPoolExhausted] (local condition, never
// the endpoint's fault), [ErrPoolClosed], or the dial error wrapped in
// [chain.ConnectError] so the chain's settlement counts it as connect evidence.
// When the CALLER's own context ends first, the error is that context's error
// instead: walking away is neither a local limit nor evidence about the peer.
func (p *Pool[C]) Acquire(ctx context.Context, addr string) (*ConnRef[C], error) {
	// The caller's context, before the budgets this pool and the round add
	// below: only ITS expiry means the caller walked away, and the error kind
	// depends on that distinction.
	parent := ctx
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		// Marked like exhaustion: a closed pool is OUR lifecycle fact, not the
		// endpoint's failure, so a round that races the teardown settles no
		// evidence against the peer.
		return nil, chain.ResourceError(ErrPoolClosed)
	}
	// The governance connection budget, when the round staged one, bounds the
	// whole establishment — the slot wait and the dial beneath it. WithTimeout
	// only tightens: an already-closer deadline (the round's own) keeps winning.
	if rd, ok := chain.RoundFrom(ctx); ok && rd.ConnectTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
		defer cancel()
	}
	return p.acquireFrom(ctx, parent, addr)
}

// acquireFrom acquires from one endpoint: slot, idle hit or dial. parent is the
// caller's context before any budget was layered on; only its expiry means the
// caller walked away rather than the pool's own budget firing.
func (p *Pool[C]) acquireFrom(ctx, parent context.Context, addr string) (*ConnRef[C], error) {
	// Drain endpoints this acquire is not visiting: an endpoint discovery has
	// stopped handing out is never asked again, so only a pool-wide sweep can
	// reclaim its parked connections.
	p.sweepIdle()
	ep := p.subPoolFor(addr)
	if ep == nil {
		return nil, chain.ResourceError(ErrPoolClosed)
	}
	select {
	case ep.sem <- struct{}{}:
	case <-ctx.Done():
		p.endAcquire(ep, addr)
		// A caller that walked away is not our ceiling refusing: its error is
		// returned unmarked, so settlement reads the abort for what it is —
		// exactly as the dial path below does. Only a live parent with a budget
		// this pool or the round added reads as exhaustion.
		if parent.Err() != nil {
			return nil, parent.Err()
		}
		p.exhausted.Add(1)
		// Marked as a LOCAL limit: our ceiling refused, the endpoint was never
		// asked anything, so the chain's settlement counts no evidence against
		// the peer. errors.Is(err, ErrPoolExhausted) still holds through
		// Unwrap.
		return nil, chain.ResourceError(ErrPoolExhausted)
	}
	p.endAcquire(ep, addr)
	// Idle hit: the sweep inside park/put keeps the stack fresh, so the top
	// entry is either reusable or dropped here. Expired entries are closed
	// only after the lock is gone.
	ic, ok, stale := p.popIdle(ep)
	p.closeConns(stale)
	if ok && p.validate != nil && time.Since(ic.idledAt) >= p.validateAfter {
		if verr := p.validate(ctx, ic.conn); verr != nil {
			// The endpoint no longer serves this connection (a server-side
			// idle timeout, a restart): discard it and dial a fresh one.
			_ = p.closeConn(ic.conn)
			ok = false
		}
	}
	if ok {
		p.hit.Add(1)
		return &ConnRef[C]{pool: p, ep: ep, addr: addr, conn: ic.conn, bornAt: ic.bornAt}, nil
	}
	// Dial on the round's context. The failure is MARKED, not settled: the
	// chain settles the round once, and the mark is what makes the dial
	// legible to that settlement.
	conn, derr := p.dial(ctx, addr)
	if derr != nil {
		p.releaseSlot(ep, addr)
		p.dialFailed.Add(1)
		// A dial the CALLER's context cut off is not evidence against the
		// peer: the refusal never got a chance to happen. A budget this pool
		// or the round added still reads as a connect failure.
		if parent.Err() != nil {
			return nil, fmt.Errorf("%w: %w", parent.Err(), derr)
		}
		return nil, chain.ConnectError(derr)
	}
	p.dialed.Add(1)
	return &ConnRef[C]{pool: p, ep: ep, addr: addr, conn: conn, bornAt: time.Now()}, nil
}

// subPoolFor returns addr's endpoint pool, creating it on first use, and takes
// a reference the caller drops with [Pool.endAcquire]. It returns nil for a
// closed pool — Acquire has already refused that case, so the nil only reaches
// a caller that raced the close.
func (p *Pool[C]) subPoolFor(addr string) *endpointPool[C] {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	ep, ok := p.subs[addr]
	if !ok {
		ep = &endpointPool[C]{sem: make(chan struct{}, p.maxActive)}
		p.subs[addr] = ep
	}
	ep.pending++
	return ep
}

// endAcquire drops the reference [Pool.subPoolFor] took. The sub-pool then
// costs nothing while it holds nothing: reapLocked removes it.
func (p *Pool[C]) endAcquire(ep *endpointPool[C], addr string) {
	p.mu.Lock()
	ep.pending--
	p.reapLocked(addr, ep)
	p.mu.Unlock()
}

// releaseSlot returns one held slot and reaps the sub-pool if that was its
// last connection. Receiving under the lock cannot block — the caller holds a
// token — and an acquire blocked SENDING guarantees the semaphore is not empty,
// so a wait is never stranded by a reap.
func (p *Pool[C]) releaseSlot(ep *endpointPool[C], addr string) {
	p.mu.Lock()
	<-ep.sem
	p.reapLocked(addr, ep)
	p.mu.Unlock()
}

// reapLocked forgets a sub-pool that holds nothing — no in-flight acquire, no
// slot taken, no parked connection — so an endpoint discovery dropped costs
// neither memory nor split budgets (a re-created sub-pool starts empty).
func (p *Pool[C]) reapLocked(addr string, ep *endpointPool[C]) {
	if p.closed || ep.pending != 0 || len(ep.sem) != 0 || len(ep.idle) != 0 {
		return
	}
	if p.subs[addr] == ep {
		delete(p.subs, addr)
	}
}

// sweepIdle closes idle connections that outlived their idle timeout at
// endpoints this acquire is not visiting. Sweeping is lazy and throttled to
// once per idle timeout, so an unused pool does no work at all; the price is
// that a dropped endpoint's connections linger for up to two idle timeouts.
// Connections are unlinked under the lock and closed outside it — a TLS
// close_notify writes with a 5s deadline and must not stall the next Acquire.
func (p *Pool[C]) sweepIdle() {
	p.mu.Lock()
	now := time.Now()
	if p.closed || now.Sub(p.lastSweep) < p.idleTimeout {
		p.mu.Unlock()
		return
	}
	p.lastSweep = now
	var stale []C
	for addr, ep := range p.subs {
		kept := ep.idle[:0]
		for _, ic := range ep.idle {
			if p.expired(ic, now) {
				stale = append(stale, ic.conn)
				p.idleCnt--
				continue
			}
			kept = append(kept, ic)
		}
		ep.idle = kept
		p.reapLocked(addr, ep)
	}
	p.mu.Unlock()
	p.closeConns(stale)
}

// popIdle takes the newest reusable idle connection. The expired ones it walks
// past are RETURNED, not closed: the caller closes them outside the pool lock.
// A TLS close_notify writes with a 5s deadline, so closing under the lock would
// stall every endpoint's Acquire behind it.
func (p *Pool[C]) popIdle(ep *endpointPool[C]) (idleConn[C], bool, []C) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var stale []C
	now := time.Now()
	for len(ep.idle) > 0 {
		top := ep.idle[len(ep.idle)-1]
		ep.idle = ep.idle[:len(ep.idle)-1]
		p.idleCnt--
		if p.expired(top, now) {
			stale = append(stale, top.conn)
			continue
		}
		return top, true, stale
	}
	return idleConn[C]{}, false, stale
}

// expired reports whether ic must not be reused: parked longer than
// idleTimeout, or older than maxLifetime — the latter judged on total age, so
// constant load cannot keep a connection alive past it.
func (p *Pool[C]) expired(ic idleConn[C], now time.Time) bool {
	if now.Sub(ic.idledAt) > p.idleTimeout {
		return true
	}
	return p.maxLifetime > 0 && now.Sub(ic.bornAt) > p.maxLifetime
}

// closeConns releases connections the pool has already unlinked. Always called
// outside the pool lock — see [Pool.popIdle].
func (p *Pool[C]) closeConns(conns []C) {
	for _, conn := range conns {
		_ = p.closeConn(conn)
	}
}

// park returns ic to its endpoint's idle stack, refusing it when the stack is
// full, the pool is closed, or the connection outlived maxLifetime — an
// over-age connection is retired here, on release, never mid-use. It reports
// whether the connection was parked.
func (p *Pool[C]) park(ep *endpointPool[C], ic idleConn[C], now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	ic.idledAt = now
	if p.closed || len(ep.idle) >= p.maxIdle || p.expired(ic, now) {
		return false
	}
	ep.idle = append(ep.idle, ic)
	p.idleCnt++
	return true
}

// Raw returns the acquired connection itself. The holder runs its protocol on
// it and then returns the ref with [ConnRef.Release] or [ConnRef.Close].
func (r *ConnRef[C]) Raw() C { return r.conn }

// Release returns the connection to the pool: parked for reuse when the
// endpoint's idle stack has room, closed otherwise. Idempotent.
func (r *ConnRef[C]) Release() {
	if r == nil || r.done {
		return
	}
	r.done = true
	if r.pool.park(r.ep, idleConn[C]{conn: r.conn, bornAt: r.bornAt}, time.Now()) {
		r.pool.releaseSlot(r.ep, r.addr)
		return
	}
	// Not parked (stack full, pool closed, or over age): discard it HERE. A
	// call to r.Close would no-op — done is already set — leaking both the
	// connection and its slot.
	_ = r.pool.closeConn(r.conn)
	r.pool.releaseSlot(r.ep, r.addr)
}

// Close discards the connection outright: the holder knows the connection is
// bad (a protocol error, a broken stream), so parking it would hand the next
// acquirer a dead connection. Idempotent.
func (r *ConnRef[C]) Close() {
	if r == nil || r.done {
		return
	}
	r.done = true
	_ = r.pool.closeConn(r.conn)
	r.pool.releaseSlot(r.ep, r.addr)
}

// PoolStats is the pool's live accounting, for readiness pages, examples and
// the OTel exporter: the gauges below plus the cumulative acquire outcomes.
// It is a SNAPSHOT — whoever wants it as a signal pulls it (an async
// instrument's callback, a readiness page); the pool pushes nothing.
type PoolStats struct {
	Active    int // connections currently held by acquirers
	Idle      int // connections parked for reuse
	Endpoints int // endpoints currently holding connections (active or parked)

	// The configured ceilings: the denominators that turn Active and Idle
	// into water levels — a leak reads as Active pinned at MaxActive, a
	// bloated pool as Idle pinned at MaxIdle.
	MaxActive int
	MaxIdle   int

	// Cumulative acquire outcomes, the pool's whole life long.
	Hit        uint64 // served from the idle stack
	Dialed     uint64 // opened a new connection
	Exhausted  uint64 // refused by the pool's own ceiling
	DialFailed uint64 // the dial itself failed
}

// Stats reports the pool's live accounting.
func (p *Pool[C]) Stats() PoolStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := PoolStats{
		Idle:       p.idleCnt,
		Endpoints:  len(p.subs),
		MaxActive:  p.maxActive,
		MaxIdle:    p.maxIdle,
		Hit:        p.hit.Load(),
		Dialed:     p.dialed.Load(),
		Exhausted:  p.exhausted.Load(),
		DialFailed: p.dialFailed.Load(),
	}
	for _, ep := range p.subs {
		s.Active += len(ep.sem)
	}
	return s
}

// Close closes the pool: every idle connection is closed and later acquires
// fail fast. Closing is idempotent.
func (p *Pool[C]) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	var idle []C
	for addr, ep := range p.subs {
		for _, ic := range ep.idle {
			idle = append(idle, ic.conn)
		}
		ep.idle = nil
		delete(p.subs, addr)
	}
	p.idleCnt = 0
	p.mu.Unlock()
	p.closeConns(idle)
	return nil
}
