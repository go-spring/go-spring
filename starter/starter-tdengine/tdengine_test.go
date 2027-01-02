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

package StarterTDengine

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	taoserrors "github.com/taosdata/driver-go/v3/errors"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// testProp is the propagator the tests hand to the operation builder.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// stubConn is a driver.Conn whose Exec/Query results are scripted and whose
// PrepareContext hands out a stubStmt recording what was bound.
type stubConn struct {
	execErr  error
	lastStmt string
	stmt     *stubStmt
	pinged   bool
	pingErr  error
	// pingBlock, when set, holds Ping until closed (to model a driver call
	// that ignores its context); pingReturned, when set, is closed as Ping
	// returns so a test can wait for the driver call to drain.
	pingBlock    chan struct{}
	pingReturned chan struct{}
}

func (c *stubConn) PrepareContext(_ context.Context, query string) (driver.Stmt, error) {
	c.lastStmt = query
	c.stmt = &stubStmt{query: query}
	return c.stmt, nil
}
func (c *stubConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}
func (c *stubConn) Close() error              { return nil }
func (c *stubConn) Begin() (driver.Tx, error) { return nil, errors.New("no transactions") }

// Ping marks that the wrapped connection was asked whether the server is alive.
func (c *stubConn) Ping(context.Context) error {
	c.pinged = true
	if c.pingBlock != nil {
		<-c.pingBlock
	}
	if c.pingReturned != nil {
		close(c.pingReturned)
	}
	return c.pingErr
}

func (c *stubConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.lastStmt = query
	return nil, c.execErr
}

func (c *stubConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.lastStmt = query
	return nil, nil
}

// stubStmt is a driver.Stmt (the context-less Exec/Query pair, as taosWS
// ships) recording the arguments of its last execution.
type stubStmt struct {
	query  string
	lastN  int
	closed bool
}

func (s *stubStmt) Close() error { s.closed = true; return nil }

// passExec is the seam fake for a governance-off executor. Production always
// hands the guarded layer a real executor, so a test that wants no governance
// gives it one that changes nothing.
type passExec struct{}

func (passExec) Execute(ctx context.Context, _ chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	return fn(ctx, new(chain.Round))
}

func (passExec) Close() error     { return nil }
func (s *stubStmt) NumInput() int { return -1 }
func (s *stubStmt) Exec(args []driver.Value) (driver.Result, error) {
	s.lastN = len(args)
	return driver.RowsAffected(1), nil
}
func (s *stubStmt) Query(args []driver.Value) (driver.Rows, error) {
	s.lastN = len(args)
	return nil, nil
}

// opLayer rewrites the operation name on its way down — the wrap protocol.
type opLayer struct{ InnerCall }

func (l opLayer) Run(ctx context.Context, op chain.Operation, call func(context.Context) error) error {
	op.Request.Action += "-wrapped"
	return l.InnerCall.Run(ctx, op, call)
}

// recordingCall records the operation that reached the tail.
type recordingCall struct{ op chain.Operation }

func (r *recordingCall) Run(ctx context.Context, op chain.Operation, call func(context.Context) error) error {
	r.op = op
	return call(ctx)
}
func (r *recordingCall) Release() error { return nil }

// TestCallWrapperApplies pins the client-level hook: a layer installed with
// SetCallWrapper sees every statement and can rewrite what the guarded layer
// declares.
func TestCallWrapperApplies(t *testing.T) {
	tail := &recordingCall{}
	slot := &clientSlot{prop: testProp, chain: NewGuardCall(tail, passExec{}, "svc")}
	c := &Client{slot: slot}
	c.SetCallWrapper(func(head InnerCall) InnerCall { return opLayer{InnerCall: head} })

	conn := guardedConn{base: &stubConn{}, slot: slot}
	_, err := conn.ExecContext(context.Background(), "CREATE DATABASE x", nil)
	assert.Error(t, err).Nil()
	assert.String(t, tail.op.Request.Action).Equal("exec-wrapped")
}

// TestGuardedConnPassThrough proves the pass-through slot runs statements inline:
// the guard is a zero-config opt-in, matching the other client adapters.
func TestGuardedConnPassThrough(t *testing.T) {
	sc := &stubConn{}
	conn := guardedConn{base: sc, slot: &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), passExec{}, "")}}

	_, err := conn.ExecContext(context.Background(), "CREATE DATABASE x", nil)
	assert.Error(t, err).Nil()
	assert.That(t, sc.lastStmt).Equal("CREATE DATABASE x")
}

// TestGuardedConnRateLimit confirms the flow-control path: once the burst is
// spent, the statement is rejected without reaching the connection.
func TestGuardedConnRateLimit(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "svc",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy:      ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1},
		}},
	}}})).Nil()
	exec := m.Wrap("svc", nil, resilience.TimeoutRetry{})

	sc := &stubConn{}
	conn := guardedConn{base: sc, slot: &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), exec, "svc")}}

	_, err = conn.ExecContext(context.Background(), "INSERT INTO t VALUES(now, 1)", nil)
	assert.Error(t, err).Nil()
	_, err = conn.ExecContext(context.Background(), "INSERT INTO t VALUES(now, 2)", nil)
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, sc.lastStmt).Equal("INSERT INTO t VALUES(now, 1)") // the rejected call never reached the conn
}

// TestDsnAddr covers the display-safe address: the first endpoint's host,
// credentials and scheme dropped; a DSN naming no endpoint has none.
func TestDsnAddr(t *testing.T) {
	assert.That(t, dsnAddr("root:taosdata@ws(127.0.0.1:6041)/power")).Equal("127.0.0.1:6041")
	assert.That(t, dsnAddr("root:taosdata@wss(db.internal:6041)/power")).Equal("db.internal:6041")
	assert.That(t, dsnAddr("root:taosdata@ws(10.0.0.1:6041,10.0.0.2:6041)/power")).Equal("10.0.0.1:6041")
	assert.That(t, dsnAddr("no-parens")).Equal("")
}

// TestGuardedStmtIsGuarded pins the parameter-binding path: preparing is a
// guarded round of its own ("prepare") and every execution of the statement
// that comes back is guarded too, declared on the SQL it was prepared with.
func TestGuardedStmtIsGuarded(t *testing.T) {
	tail := &recordingCall{}
	slot := &clientSlot{prop: testProp, chain: NewGuardCall(tail, passExec{}, "svc")}
	sc := &stubConn{}
	conn := guardedConn{base: sc, slot: slot}

	stmt, err := conn.PrepareContext(context.Background(), "INSERT INTO t VALUES(?, ?)")
	assert.Error(t, err).Nil()
	assert.That(t, tail.op.Request.Action).Equal("prepare")

	_, err = stmt.Exec([]driver.Value{int64(1), int64(2)})
	assert.Error(t, err).Nil()
	assert.That(t, tail.op.Request.Action).Equal("exec")
	assert.That(t, sc.stmt.lastN).Equal(2)
	assert.That(t, sc.stmt.closed).False()
	assert.Error(t, stmt.Close()).Nil()
	assert.That(t, sc.stmt.closed).True()
}

// TestGuardedStmtRateLimit confirms the flow-control path covers bound
// executions: once the burst is spent, the statement is rejected without
// reaching the driver's statement.
func TestGuardedStmtRateLimit(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "svc",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy:      ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1},
		}},
	}}})).Nil()
	exec := m.Wrap("svc", nil, resilience.TimeoutRetry{})

	sc := &stubConn{}
	// The prepare is guarded too and would spend the single token: build the
	// statement first, then install the limiter ahead of it.
	conn := guardedConn{base: sc, slot: &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), passExec{}, "svc")}}
	_, err = conn.PrepareContext(context.Background(), "INSERT INTO t VALUES(?)")
	assert.Error(t, err).Nil()
	slot := &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), exec, "svc")}
	gs := guardedStmt{base: sc.stmt, slot: slot, query: sc.stmt.query}

	_, err = gs.Exec([]driver.Value{int64(1)})
	assert.Error(t, err).Nil()
	_, err = gs.Exec([]driver.Value{int64(2)})
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, sc.stmt.lastN).Equal(1)
}

// TestServerReplyIsAnswer pins the blame rule: an error carrying a server code
// is the server's verdict on the statement (marked as an answer, so it is no
// endpoint-failure evidence), while the driver's local errors are not.
func TestServerReplyIsAnswer(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"server-coded reply", &taoserrors.TaosError{Code: 0x2603, ErrStr: "Table does not exist"}, true},
		{"local UNKNOWN", &taoserrors.TaosError{Code: taoserrors.UNKNOWN, ErrStr: "websocket does not support transaction"}, false},
		{"invalid connection", taoserrors.ErrTscInvalidConnection, false},
		{"not a driver error", errors.New("dial tcp: refused"), false},
		{"nil", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := answerError(c.err)
			assert.That(t, chain.IsAnswerError(got)).Equal(c.want)
			if c.err != nil {
				assert.That(t, errors.Is(got, c.err)).True() // the driver's error is still there
			}
		})
	}
}

// TestGuardedConnMarksServerReply runs the marking through the connection:
// a server-coded reply from ExecContext reaches the caller wrapped as an
// answer.
func TestGuardedConnMarksServerReply(t *testing.T) {
	sc := &stubConn{execErr: &taoserrors.TaosError{Code: 0x2603, ErrStr: "Table does not exist"}}
	conn := guardedConn{base: sc, slot: &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), passExec{}, "svc")}}
	_, err := conn.ExecContext(context.Background(), "SELECT * FROM missing", nil)
	assert.That(t, chain.IsAnswerError(err)).True()
}

// TestClientStats translates database/sql's accounting and the slot's dial
// counters onto the family's snapshot.
func TestClientStats(t *testing.T) {
	slot := &clientSlot{maxActive: 8, maxIdle: 2}
	slot.dialed.Add(3)
	slot.dialFailed.Add(1)
	db := sql.OpenDB(guardedConnector{base: stubConnector{conn: &stubConn{}}, slot: slot})
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	c := &Client{DB: db, slot: slot}

	assert.That(t, c.stats()).Equal(connpool.PoolStats{
		MaxActive: 8, MaxIdle: 2, Dialed: 3, DialFailed: 1,
	})

	conn, err := db.Conn(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, c.stats()).Equal(connpool.PoolStats{
		Active: 1, MaxActive: 8, MaxIdle: 2, Endpoints: 1, Dialed: 4, DialFailed: 1,
	})
	_ = conn.Close()
}

// TestGuardedConnPingIsExempt pins the probe's exemption: a ping reaches the
// wrapped connection's own ping — so it asks the server, not just the pool —
// and never enters the chain, so no operation is declared for it.
func TestGuardedConnPingIsExempt(t *testing.T) {
	tail := &recordingCall{}
	sc := &stubConn{pingErr: errors.New("server down")}
	conn := guardedConn{base: sc, slot: &clientSlot{prop: testProp, chain: NewGuardCall(tail, passExec{}, "svc")}}

	// The ping is driven the way the probe drives it: through database/sql.
	db := sql.OpenDB(guardedConnector{base: stubConnector{conn: sc}, slot: conn.slot})
	t.Cleanup(func() { _ = db.Close() })

	assert.That(t, sc.pinged).False()
	err := db.PingContext(context.Background())
	assert.That(t, err.Error()).Equal("server down")
	assert.That(t, sc.pinged).True()
	assert.That(t, tail.op.Request.Action).Equal("") // the chain never saw it
}

// TestHealthCheckBoundsPingByTimeout proves the starter's own probe returns at
// ping-timeout even though the driver's Ping ignores request contexts.
func TestHealthCheckBoundsPingByTimeout(t *testing.T) {
	release := make(chan struct{})
	returned := make(chan struct{})
	sc := &stubConn{pingBlock: release, pingReturned: returned}
	slot := &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), passExec{}, "svc")}
	db := sql.OpenDB(guardedConnector{base: stubConnector{conn: sc}, slot: slot})
	t.Cleanup(func() { _ = db.Close() })
	cl := &Client{DB: db, slot: slot, pingTimeout: 50 * time.Millisecond}

	start := time.Now()
	err := HealthCheck(context.Background(), cl)
	assert.Error(t, err).Matches("ping timed out after 50ms")
	assert.That(t, time.Since(start) < time.Second).True()
	// The driver call is not cancelled by the context (taosWS ignores it); it
	// ends when the underlying call does, and the probe goroutine drains.
	close(release)
	<-returned
}

// TestHealthCheckReturnsDriverError proves a driver answer is returned as-is.
func TestHealthCheckReturnsDriverError(t *testing.T) {
	sc := &stubConn{pingErr: errors.New("server down")}
	slot := &clientSlot{prop: testProp, chain: NewGuardCall(NewRawCall(), passExec{}, "svc")}
	db := sql.OpenDB(guardedConnector{base: stubConnector{conn: sc}, slot: slot})
	t.Cleanup(func() { _ = db.Close() })
	cl := &Client{DB: db, slot: slot}

	assert.Error(t, HealthCheck(context.Background(), cl)).Matches("server down")
	assert.That(t, sc.pinged).True()
}

// stubConnector hands out a fixed connection.
type stubConnector struct{ conn driver.Conn }

func (c stubConnector) Connect(context.Context) (driver.Conn, error) { return c.conn, nil }
func (stubConnector) Driver() driver.Driver                          { return nil }
