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

package gormcore

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

// SeedEndpoint picks the endpoint a discovery-routed client is opened over: the
// first healthy one, any one when none is marked healthy — and an error when the
// snapshot is empty, which is the boot fail-fast every discovery-routed client
// keeps. gorm's Initialize (mysql/clickhouse run a version query) and its
// automatic ping dial this endpoint, so it must be a live node; every governed
// round is routed to that round's picked peer afterwards.
func SeedEndpoint(ctx context.Context, resolver discovery.Resolver, system, service string) (string, error) {
	eps, err := resolver(ctx)
	if err != nil {
		return "", errutil.Explain(err, "%s: resolve service %s", system, service)
	}
	if len(eps) == 0 {
		return "", errutil.Explain(nil, "%s: discovery returned no endpoints for %q", system, service)
	}
	for _, ep := range eps {
		if ep.Healthy {
			return ep.Addr, nil
		}
	}
	return eps[0].Addr, nil
}

// endpointSweepInterval bounds how often the router re-reads the discovery
// snapshot to reclaim pools for endpoints that left. Freshness of SELECTION is
// not this interval's job — every Pick reads the resolver itself; this only
// decides when a departed endpoint's pool is closed.
var endpointSweepInterval = time.Second

// errRouterClosed is what a call routed after teardown reports.
var errRouterClosed = errors.New("gorm: routing pool is closed")

// endpointPool is the gorm database/sql seam that pins a statement to the
// endpoint its round picked. A single *sql.DB cannot vary its dial target per
// call, so the router keeps one *sql.DB per discovered "host:port" and hands the
// round's peer's pool to the driver — a retry re-picks and therefore lands on
// another pool, and a republished endpoint set opens/closes pools instead of
// waiting for connections to age out.
//
// It is also the transaction seam: [endpointPool.BeginTx] picks one peer, binds
// the *sql.Tx to that peer's pool, and settles the peer once at Commit/Rollback.
// Statements inside the transaction run on that connection and are NOT
// re-addressed (the resilience callbacks hand them a picker-free executor).
//
// A call with no round staged (a warm-up, or a caller reaching the pool
// directly) runs on the seed pool — the endpoint the client was opened over.
type endpointPool struct {
	service  string
	picker   loadbalance.Picker
	resolver discovery.Resolver
	open     func(addr string) (*sql.DB, error)
	pool     PoolConfig

	seed     *sql.DB
	seedAddr string

	mu        sync.Mutex
	pools     map[string]*sql.DB
	lastSweep time.Time
	closed    bool
}

// newEndpointPool builds the router over the seed pool (already open) and the
// per-address opener. resolver feeds both selection (through picker) and the
// reclamation sweep; it must not be nil.
func newEndpointPool(service string, seedAddr string, seed *sql.DB,
	open func(addr string) (*sql.DB, error), picker loadbalance.Picker,
	resolver discovery.Resolver, pool PoolConfig) *endpointPool {
	return &endpointPool{
		service:  service,
		picker:   picker,
		resolver: resolver,
		open:     open,
		pool:     pool,
		seed:     seed,
		seedAddr: seedAddr,
		pools:    map[string]*sql.DB{},
	}
}

// route returns the pool a call runs on: the round's picked peer when a round is
// staged, the seed otherwise. Settling a round's peer is the loadbalance layer's
// job — the router only routes.
func (p *endpointPool) route(ctx context.Context) (*sql.DB, error) {
	addr := ""
	if rd, ok := chain.RoundFrom(ctx); ok {
		addr = rd.Peer.Addr
	}
	if addr == "" || addr == p.seedAddr {
		p.sweep("")
		return p.seed, nil
	}
	db, err := p.poolFor(addr)
	if err != nil {
		return nil, err
	}
	// keep the pool this call is about to use: a snapshot taken between Pick and
	// sweep could otherwise reclaim it.
	p.sweep(addr)
	return db, nil
}

// poolFor returns the pool for addr, opening it on first use.
func (p *endpointPool) poolFor(addr string) (*sql.DB, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errRouterClosed
	}
	if db, ok := p.pools[addr]; ok {
		p.mu.Unlock()
		return db, nil
	}
	p.mu.Unlock()

	// sql.OpenDB does not dial, so opening outside the lock is cheap.
	db, err := p.open(addr)
	if err != nil {
		return nil, err
	}
	if err := applyPoolSQL(db, p.pool); err != nil {
		_ = db.Close()
		return nil, err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = db.Close()
		return nil, errRouterClosed
	}
	if existing, ok := p.pools[addr]; ok {
		p.mu.Unlock()
		_ = db.Close()
		return existing, nil
	}
	p.pools[addr] = db
	p.mu.Unlock()
	return db, nil
}

// sweep closes pools for endpoints the resolver no longer reports. It keeps the
// seed pool (the client was opened over it and non-governed calls fall back to
// it), keeps keep — the pool the current call is about to use — and keeps every
// pool when the snapshot is unreadable: a registry hiccup must not tear down
// working pools.
func (p *endpointPool) sweep(keep string) {
	if p.resolver == nil {
		return
	}
	p.mu.Lock()
	if p.closed || (!p.lastSweep.IsZero() && time.Since(p.lastSweep) < endpointSweepInterval) {
		p.mu.Unlock()
		return
	}
	p.lastSweep = time.Now()
	p.mu.Unlock()

	eps, err := p.resolver(log.RootFields())
	if err != nil || len(eps) == 0 {
		return
	}
	live := make(map[string]struct{}, len(eps))
	for _, ep := range eps {
		live[ep.Addr] = struct{}{}
	}

	p.mu.Lock()
	var dead []*sql.DB
	for addr, db := range p.pools {
		if _, ok := live[addr]; ok || addr == keep {
			continue
		}
		delete(p.pools, addr)
		dead = append(dead, db)
	}
	p.mu.Unlock()

	// Closing a *sql.DB only affects idle connections; ones in use are closed
	// when they are returned.
	for _, db := range dead {
		_ = db.Close()
	}
}

// GetDBConn reports the seed pool, so gorm's db.DB() and our own Stats/health
// helpers have a concrete handle. It is NOT the routing pool: callers that need
// per-round routing must go through the connector methods below.
func (p *endpointPool) GetDBConn() (*sql.DB, error) {
	return p.seed, nil
}

func (p *endpointPool) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	db, err := p.route(ctx)
	if err != nil {
		return nil, err
	}
	return db.PrepareContext(ctx, query)
}

func (p *endpointPool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	db, err := p.route(ctx)
	if err != nil {
		return nil, err
	}
	return db.ExecContext(ctx, query, args...)
}

func (p *endpointPool) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	db, err := p.route(ctx)
	if err != nil {
		return nil, err
	}
	return db.QueryContext(ctx, query, args...)
}

func (p *endpointPool) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	db, err := p.route(ctx)
	if err != nil {
		// QueryRowContext cannot report an error itself; running on the seed
		// pool surfaces one at Scan, which is where gorm reads it.
		return p.seed.QueryRowContext(ctx, query, args...)
	}
	return db.QueryRowContext(ctx, query, args...)
}

// BeginTx implements gorm.ConnPoolBeginner: it picks one peer for the whole
// transaction, opens the transaction on that peer's pool, and returns a conn
// wrapper that settles the peer exactly once at Commit or Rollback. gorm accepts
// any [gorm.ConnPool] here, so the settlement rides the commit path.
func (p *endpointPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	if p.picker == nil {
		// No selection configured: the seed endpoint is the only target.
		tx, err := p.seed.BeginTx(ctx, opts)
		if err != nil {
			return nil, err
		}
		return &txConn{tx: tx, ctx: ctx}, nil
	}
	peer, err := p.picker.Pick(ctx, balancer.PickInfo{}, nil)
	if err != nil {
		return nil, err
	}
	db, err := p.poolFor(peer.Addr)
	if err != nil {
		peer.Complete(ctx, err)
		return nil, err
	}
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		peer.Complete(ctx, err)
		return nil, err
	}
	return &txConn{tx: tx, peer: peer, ctx: ctx}, nil
}

// Ping probes one live endpoint — the round-trip a readiness check should make —
// preferring the endpoint selection's current generation and falling back to the
// seed when nothing is pickable. It goes straight to a pool: the probe must not
// open an operation span or spend limiter/budget, only settle the picked peer
// with the probe's outcome.
func (p *endpointPool) Ping(ctx context.Context) error {
	if p.picker != nil {
		peer, err := p.picker.Pick(ctx, balancer.PickInfo{}, nil)
		if err == nil {
			db, derr := p.poolFor(peer.Addr)
			if derr == nil {
				derr = db.PingContext(ctx)
			}
			peer.Complete(ctx, derr)
			if derr == nil {
				return nil
			}
			return derr
		}
	}
	return p.seed.PingContext(ctx)
}

// Stats aggregates the pools' database/sql counters. MaxOpenConnections reports
// 0 ("unlimited") when any pool is unlimited, else their sum.
func (p *endpointPool) Stats() sql.DBStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out sql.DBStats
	maxOpenLimited := true
	pools := make([]*sql.DB, 0, len(p.pools)+1)
	pools = append(pools, p.seed)
	for _, db := range p.pools {
		pools = append(pools, db)
	}
	for _, db := range pools {
		s := db.Stats()
		out.OpenConnections += s.OpenConnections
		out.InUse += s.InUse
		out.Idle += s.Idle
		out.WaitCount += s.WaitCount
		out.WaitDuration += s.WaitDuration
		out.MaxIdleClosed += s.MaxIdleClosed
		out.MaxIdleTimeClosed += s.MaxIdleTimeClosed
		out.MaxLifetimeClosed += s.MaxLifetimeClosed
		if s.MaxOpenConnections == 0 {
			maxOpenLimited = false
		} else {
			out.MaxOpenConnections += s.MaxOpenConnections
		}
	}
	if !maxOpenLimited {
		out.MaxOpenConnections = 0
	}
	return out
}

// Close closes every pool, seed included. The router is unusable afterwards.
func (p *endpointPool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	pools := make([]*sql.DB, 0, len(p.pools)+1)
	pools = append(pools, p.seed)
	for _, db := range p.pools {
		pools = append(pools, db)
	}
	p.pools = nil
	p.mu.Unlock()

	var first error
	for _, db := range pools {
		if err := db.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// txConn is the [gorm.ConnPool] a transaction runs on: every statement is
// delegated to the bound *sql.Tx, and the peer that connection belongs to is
// settled exactly once, when the transaction commits or rolls back.
type txConn struct {
	tx   *sql.Tx
	peer chain.Peer
	ctx  context.Context
	once sync.Once
}

func (t *txConn) settle(err error) {
	t.once.Do(func() { t.peer.Complete(t.ctx, err) })
}

func (t *txConn) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, query)
}

func (t *txConn) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, query, args...)
}

func (t *txConn) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, args...)
}

func (t *txConn) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

func (t *txConn) StmtContext(ctx context.Context, stmt *sql.Stmt) *sql.Stmt {
	return t.tx.StmtContext(ctx, stmt)
}

func (t *txConn) Commit() error {
	err := t.tx.Commit()
	t.settle(err)
	return err
}

func (t *txConn) Rollback() error {
	err := t.tx.Rollback()
	t.settle(err)
	return err
}

// RoundConnectTimeout tightens ctx with the round's connect budget, if one was
// staged. A dialect's per-endpoint dial hook calls it so an endpoint dial keeps
// paying the governance connect-timeout instead of the static dial timeout.
func RoundConnectTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if rd, ok := chain.RoundFrom(ctx); ok && rd.ConnectTimeout > 0 {
		return context.WithTimeout(ctx, rd.ConnectTimeout)
	}
	return ctx, func() {}
}
