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
	"database/sql/driver"
	"errors"
	"sync"
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/stdlib/testing/assert"
)

// hits counts, per endpoint address, the statements and pings a fake pool saw.
type hits struct {
	mu    sync.Mutex
	exec  map[string]int
	pings map[string]int
}

func newHits() *hits {
	return &hits{exec: map[string]int{}, pings: map[string]int{}}
}

func (h *hits) addExec(addr string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.exec[addr]++
}

func (h *hits) addPing(addr string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pings[addr]++
}

func (h *hits) execCount(addr string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exec[addr]
}

func (h *hits) pingCount(addr string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pings[addr]
}

// recordingConnector opens one fake connection bound to addr.
type recordingConnector struct {
	addr string
	h    *hits
}

func (c recordingConnector) Connect(context.Context) (driver.Conn, error) {
	return recordingConn{addr: c.addr, h: c.h}, nil
}
func (c recordingConnector) Driver() driver.Driver { return recordingDriver{} }

type recordingDriver struct{}

func (recordingDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("use the connector")
}

type recordingConn struct {
	addr string
	h    *hits
}

func (c recordingConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}
func (c recordingConn) Close() error              { return nil }
func (c recordingConn) Begin() (driver.Tx, error) { return recordingTx{}, nil }
func (c recordingConn) Ping(context.Context) error {
	c.h.addPing(c.addr)
	return nil
}
func (c recordingConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	c.h.addExec(c.addr)
	return driver.RowsAffected(0), nil
}
func (c recordingConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return recordingTx{}, nil
}

type recordingTx struct{}

func (recordingTx) Commit() error   { return nil }
func (recordingTx) Rollback() error { return nil }

// fakeResolver is a mutable endpoint snapshot.
type fakeResolver struct {
	mu    sync.Mutex
	addrs []string
}

func (r *fakeResolver) set(addrs ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addrs = addrs
}

func (r *fakeResolver) resolve(context.Context) ([]discovery.Endpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	eps := make([]discovery.Endpoint, 0, len(r.addrs))
	for _, a := range r.addrs {
		eps = append(eps, discovery.Endpoint{Addr: a, Healthy: true, Weight: 1})
	}
	return eps, nil
}

// fakePicker always picks addr and records every settlement.
type fakePicker struct {
	addr    string
	settled []error
}

func (p *fakePicker) Pick(context.Context, balancer.PickInfo, []string) (chain.Peer, error) {
	return chain.NewPeer(discovery.Endpoint{Addr: p.addr},
		func(_ context.Context, _ discovery.Endpoint, err error) {
			p.settled = append(p.settled, err)
		}), nil
}

func newTestPool(h *hits, seedAddr string, picker *fakePicker, r *fakeResolver) *endpointPool {
	open := func(addr string) (*sql.DB, error) {
		return sql.OpenDB(recordingConnector{addr: addr, h: h}), nil
	}
	seed, err := open(seedAddr)
	if err != nil {
		panic(err)
	}
	var p loadbalance.Picker
	if picker != nil {
		p = picker
	}
	return newEndpointPool("svc", seedAddr, seed, open, p, r.resolve, PoolConfig{})
}

func withRoundPeer(ctx context.Context, addr string) context.Context {
	rec := &chain.Recorder{}
	rd := rec.NewRound()
	rd.Peer = chain.NewPeer(discovery.Endpoint{Addr: addr}, nil)
	return chain.WithRound(ctx, rd)
}

// TestEndpointPoolRoutesToRoundPeer is the core seam: the statement runs on the
// pool of the peer loadbalance staged for this round, not on the seed.
func TestEndpointPoolRoutesToRoundPeer(t *testing.T) {
	h := newHits()
	r := &fakeResolver{}
	r.set("seed:1", "peer:2")
	p := newTestPool(h, "seed:1", nil, r)

	_, err := p.ExecContext(withRoundPeer(context.Background(), "peer:2"), "select 1")
	assert.Error(t, err).Nil()

	assert.That(t, h.execCount("peer:2")).Equal(1)
	assert.That(t, h.execCount("seed:1")).Equal(0)
}

// TestEndpointPoolSeedOutsideRound pins the fallback: a call that never entered
// a governed round (a warm-up, a driver reaching the pool directly) runs on the
// endpoint the client was opened over.
func TestEndpointPoolSeedOutsideRound(t *testing.T) {
	h := newHits()
	r := &fakeResolver{}
	r.set("seed:1")
	p := newTestPool(h, "seed:1", nil, r)

	_, err := p.ExecContext(context.Background(), "select 1")
	assert.Error(t, err).Nil()
	assert.That(t, h.execCount("seed:1")).Equal(1)
}

// TestEndpointPoolSweepClosesDeparted proves a republished endpoint set reclaims
// the pools that left: the 1s throttle is shrunk for the test.
func TestEndpointPoolSweepClosesDeparted(t *testing.T) {
	old := endpointSweepInterval
	endpointSweepInterval = 0
	t.Cleanup(func() { endpointSweepInterval = old })

	h := newHits()
	r := &fakeResolver{}
	r.set("seed:1", "gone:3")
	p := newTestPool(h, "seed:1", nil, r)

	_, err := p.ExecContext(withRoundPeer(context.Background(), "gone:3"), "select 1")
	assert.Error(t, err).Nil()

	r.set("seed:1")
	_, err = p.ExecContext(context.Background(), "select 1")
	assert.Error(t, err).Nil()

	p.mu.Lock()
	_, stillThere := p.pools["gone:3"]
	p.mu.Unlock()
	assert.That(t, stillThere).Equal(false)
}

// TestEndpointPoolBeginTxBindsAndSettles pins the transaction seam: Begin picks
// one peer, statements run on that peer, and the peer is settled exactly once at
// Commit.
func TestEndpointPoolBeginTxBindsAndSettles(t *testing.T) {
	h := newHits()
	r := &fakeResolver{}
	r.set("seed:1", "peer:9")
	picker := &fakePicker{addr: "peer:9"}
	p := newTestPool(h, "seed:1", picker, r)

	conn, err := p.BeginTx(context.Background(), nil)
	assert.Error(t, err).Nil()

	_, err = conn.ExecContext(context.Background(), "insert 1")
	assert.Error(t, err).Nil()
	assert.That(t, h.execCount("peer:9")).Equal(1)

	committer, ok := conn.(interface{ Commit() error })
	assert.That(t, ok).Equal(true)
	assert.Error(t, committer.Commit()).Nil()
	assert.That(t, len(picker.settled)).Equal(1)
	assert.Error(t, picker.settled[0]).Nil()
}

// TestEndpointPoolPingProbesOneLivePeer pins readiness: the probe picks under the
// current selection and settles that peer with the probe's outcome.
func TestEndpointPoolPingProbesOneLivePeer(t *testing.T) {
	h := newHits()
	r := &fakeResolver{}
	r.set("seed:1", "peer:9")
	picker := &fakePicker{addr: "peer:9"}
	p := newTestPool(h, "seed:1", picker, r)

	assert.Error(t, p.Ping(context.Background())).Nil()
	assert.That(t, h.pingCount("peer:9")).Equal(1)
	assert.That(t, len(picker.settled)).Equal(1)
	assert.Error(t, picker.settled[0]).Nil()
}
