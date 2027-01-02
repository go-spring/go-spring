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

// driver.go is the "construction seam" concept of this starter: the Driver
// interface + the bundled DefaultDriver, which owns full client assembly —
// parsing the DSN into a taosWS connector, wrapping it in the guarded
// connector/conn pair, and building the *sql.DB pool. It mirrors
// starter-gorm-mysql's driver shape. Each statement's identity is [operation],
// also here — a declaration only — the signals (span, duration metrics, access log) are emitted by the resilience layer.

package StarterTDengine

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/url"
	"sync/atomic"

	taoserrors "github.com/taosdata/driver-go/v3/errors"
	taosws "github.com/taosdata/driver-go/v3/taosWS"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a TDengine client (the starter's Client
// wrapper). It is a CONTAINER BEAN: the starter registers the bundled
// [DefaultDriver] unconditionally, and a company or umbrella starter may provide
// its own Driver bean — the entry's ${driver} key decides which one an instance
// is built through. A custom driver is a bean, so it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time.
//
// CreateClient returns the module's exported [Client] — the wrapper apps inject
// — not the raw *sql.DB, so a driver takes part in the type the rest of the
// ecosystem sees. It returns the client COMPLETE: runtime supplies the
// container's facilities (see [outbound.Runtime]), which [NewClient] applies
// while building. Nothing patches the client afterwards.
//
// runtime is one object rather than a parameter per capability so this interface
// — which every company driver implements — stays stable as capabilities are
// added. A driver that has no use for one of its authorities simply ignores it.
//
// Every client under ${spring.tdengine} is built through the Driver bean its
// ${driver} key selects, and per-instance differences are expressed through
// [Config].
//
// name is the config entry's key (spring.tdengine.<name>), passed as an argument rather
// than carried on Config — Config stays a pure projection of the entry's
// properties, and the instance name is the map key, not a value in it. Every
// Driver constructor in this project takes it whether or not a given
// implementation uses it, so a custom driver always has the instance's
// identity at hand. name is OPAQUE to the driver: use it for logs, errors and
// labels, and pass it down to what it builds — but never branch on it.
// Per-instance differences belong in [Config]; picking another implementation
// belongs to the entry's ${driver} key.
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient creates a new TDengine client from the provided configuration.
// It owns the driver-specific half of assembly — parsing the DSN into a taosWS
// connector — and hands the connector to [NewClient], which builds the guarded
// pool so the starter can route per-statement resilience + observability
// (database/sql offers no transport to swap, so the guard rides the driver.Conn
// level). runtime is passed straight through to [NewClient], so the client is
// assembled complete — identity and governance both applied — before it is
// returned. It does not run the startup ping probe, which is the starter's
// lifecycle concern (newClient in starter.go).
func (DefaultDriver) CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error) {
	cfg, err := taosws.ParseDSN(config.DSN)
	if err != nil {
		return nil, errutil.Explain(err, "tdengine: invalid dsn")
	}
	if err = applyTLS(cfg, config.TLS); err != nil {
		return nil, err
	}
	conn, err := taosws.NewConnector(cfg)
	if err != nil {
		return nil, errutil.Explain(err, "tdengine: connector failed")
	}
	// NewClient is the only way to build a Client: it fixes the identity,
	// installs the per-statement guard and applies governance (see [NewClient]),
	// so the client it returns is complete.
	return NewClient(conn, config, runtime), nil
}

// applyTLS maps the shared tls block onto the taosWS config: enabled forces
// every endpoint to the wss scheme (single-endpoint DSNs carry the scheme in
// Net, multi-endpoint DSNs in the Endpoints list, so both are rewritten), and
// insecure-skip-verify turns on the driver's SkipVerify. The driver has no hook
// for CA/cert/key/server-name, which Config.Validate rejects.
func applyTLS(cfg *taosws.Config, t security.TLSConfig) error {
	if t.Enabled {
		cfg.Net = "wss"
		for i, ep := range cfg.Endpoints {
			u, err := url.Parse(ep)
			if err != nil {
				return errutil.Explain(err, "tdengine: parse endpoint %q for tls", ep)
			}
			u.Scheme = "wss"
			cfg.Endpoints[i] = u.String()
		}
	}
	if t.InsecureSkipVerify {
		cfg.SkipVerify = true
	}
	return nil
}

// clientSlot carries the resilience executor [NewClient] installs. Connections
// consult it on every statement; until it is set it is transparent (nil exec).
type clientSlot struct {
	// chain is the per-statement execution seam every pooled connection
	// consults. Reorganize it with [Client.SetCallWrapper]; build-time only.
	chain InnerCall
	// prop names the traffic class on each statement's operation.
	prop traffic.Propagator

	// maxActive is the pool's configured ceiling, reported as the limit
	// gauge's denominator (database/sql's own MaxOpenConnections reads 0
	// when unlimited).
	maxActive int
	// maxIdle is the pool's configured idle depth, the idle limit gauge's
	// denominator.
	maxIdle int
	// dialed and dialFailed count the pool's connection attempts by outcome:
	// incremented at [guardedConnector.Connect], the one place a connection
	// is born. Cumulative, the pool's whole life long.
	dialed     atomic.Uint64
	dialFailed atomic.Uint64
}

// InnerCall is the seam every statement runs through, one chain per client.
// database/sql offers no interceptor chain, so this interface is the ONLY way
// to modify what happens under the guarded connection.
//
// The operation is built where it is known (the statement text) and handed in;
// the guarded layer names its service and runs it under the executor. Install a
// custom layer with [Client.SetCallWrapper].
//
// Release follows the chain protocol; [Client.Close] is the head's
// Release().
type InnerCall interface {
	// Run executes one statement declared as op, with call doing the work
	// under the per-round context.
	Run(ctx context.Context, op chain.Operation, call func(context.Context) error) error
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
}

// RawCall is the adapter layer at the tail: it runs call with the context the
// layers above derived. It holds no resource of its own.
type RawCall struct{}

// NewRawCall builds the adapter tail.
func NewRawCall() *RawCall { return &RawCall{} }

// Release is the protocol's pass-through: the pool is closed by
// [Client.Close], not the chain.
func (r *RawCall) Release() error { return nil }

// Run executes call with the per-round context.
func (r *RawCall) Run(ctx context.Context, _ chain.Operation, call func(context.Context) error) error {
	return call(ctx)
}

// GuardCall is the governed layer: it names the service on the operation and
// runs the statement under the client's executor. It owns the executor, so its
// Release closes it.
type GuardCall struct {
	next    InnerCall
	exec    chain.Executor
	service string
}

// NewGuardCall builds the guarded layer over next.
func NewGuardCall(next InnerCall, exec chain.Executor, service string) *GuardCall {
	return &GuardCall{next: next, exec: exec, service: service}
}

// Run executes one statement under the executor.
func (g *GuardCall) Run(ctx context.Context, op chain.Operation, call func(context.Context) error) error {
	// Name the service on the operation: the fault layer matches its rules on
	// it and sits outside this executor.
	op.Service = g.service
	_, err := chain.Run(ctx, g.exec, op, func(attemptCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Run(attemptCtx, op, call)
	})
	return err
}

// Release tears down the layer under it, then closes the executor this layer owns.
func (g *GuardCall) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}

// guardedConnector wraps a driver.Connector so every connection it hands out
// is a guardedConn.
type guardedConnector struct {
	base driver.Connector
	slot *clientSlot
}

// Connect returns a guarded connection. The dial sits outside every statement's
// round (database/sql acquires the connection before ExecContext is reached),
// so it is counted here rather than governed: dialed on success, dialFailed
// on failure. taosWS ignores the context it is handed, so the dial carries no
// deadline of its own beyond the driver's.
func (c guardedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	raw, err := c.base.Connect(ctx)
	if err != nil {
		c.slot.dialFailed.Add(1)
		return nil, err
	}
	c.slot.dialed.Add(1)
	return guardedConn{base: raw, slot: c.slot}, nil
}

// Driver returns the wrapped connector's driver.
func (c guardedConnector) Driver() driver.Driver { return c.base.Driver() }

// guardedConn routes statements through the slot's executor when applied.
// Everything else delegates to the wrapped taosWS connection. This is the
// TDengine seam of resilience and observability: database/sql has no interceptor
// chain, so the guard lives at the driver.Conn level — the database/sql analog of
// the gorm callback chain and the http.RoundTripper adapters.
//
// The statement's semantic identity is built where it is known — here, from the
// statement text (see [operation]) — and passed EXPLICITLY as the operation
// argument to [chain.Run], which reads it at Execute entry. The executor is
// also the one emitter of the span, the metrics and the access log; this layer
// only names the call.
type guardedConn struct {
	base driver.Conn
	slot *clientSlot
}

// ExecContext names the statement, then runs it through the executor, which
// emits the call's signals. When no executor is applied the statement runs
// inline and the operation is inert.
func (g guardedConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	var res driver.Result
	err := g.run(ctx, operation(ctx, g.slot.prop, "exec", query), func(ctx context.Context) error {
		var err error
		res, err = execContext(g.base, ctx, query, args)
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// QueryContext names the statement, then runs it through the executor, which
// emits the call's signals. When no executor is applied the statement runs
// inline and the operation is inert.
func (g guardedConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	var rows driver.Rows
	err := g.run(ctx, operation(ctx, g.slot.prop, "query", query), func(ctx context.Context) error {
		var err error
		rows, err = queryContext(g.base, ctx, query, args)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// run executes call under the slot's resilience executor with op as the
// statement's identity. [chain.Run] is the shared seam: a protection
// rejection is returned verbatim, a fault injector's short-circuited error is
// preferred over a nil call error, and the operation's own error is returned
// otherwise. When no executor is applied, Run runs the call inline, so the
// operation is ignored — the zero-config pass-through.
//
// A server reply that carries an error is marked [chain.AnswerError] before the
// chain settles the round: the server received the statement and answered it
// (a syntax error, a missing table, a rejected insert), so it is alive and
// serving and the error is a verdict on the request, not endpoint-failure
// evidence — the breaker and the suspension tracker must not read it as one.
// The caller still gets the driver's own error through Unwrap. This is the
// redis family's rule for a server-side reply error (redis.Error), applied to
// the one word driver-go publishes: every server-coded *taoserrors.TaosError is
// such a reply, while the driver's local errors carry the UNKNOWN (0xffff) or
// invalid-connection (0x020B) codes and stay unmarked. No finer split (client
// fault vs. server fault) is made — driver-go publishes no code table — and no
// retry class is declared for the same reason: "transient" cannot be told
// apart from "permanent client error".
func (g guardedConn) run(ctx context.Context, op chain.Operation, call func(context.Context) error) error {
	return g.slot.chain.Run(ctx, op, func(ctx context.Context) error {
		return answerError(call(ctx))
	})
}

// answerError marks err as a server reply when it is one; every other error is
// returned as is.
func answerError(err error) error {
	var te *taoserrors.TaosError
	if errors.As(err, &te) && te.Code != taoserrors.UNKNOWN && te.Code != taoserrors.TSC_INVALID_CONNECTION {
		return chain.AnswerError(err)
	}
	return err
}

// PrepareContext prepares a guarded statement. Preparing is a round trip of
// its own (the driver initializes a server-side statement handle and sends it
// the SQL), so it runs through the chain like any other statement, named
// "prepare"; the statement it returns is a [guardedStmt], whose executions are
// guarded too — the parameter-binding path is the high-throughput one for a
// time-series workload, and it must not be the unguarded one.
func (g guardedConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	var stmt driver.Stmt
	err := g.run(ctx, operation(ctx, g.slot.prop, "prepare", query), func(ctx context.Context) error {
		var err error
		stmt, err = prepareContext(g.base, ctx, query)
		return err
	})
	if err != nil {
		return nil, err
	}
	return guardedStmt{base: stmt, slot: g.slot, query: query}, nil
}

// Prepare is the context-less Prepare, satisfied through PrepareContext.
func (g guardedConn) Prepare(query string) (driver.Stmt, error) {
	return g.PrepareContext(log.RootFields(), query)
}

// Ping delegates to the wrapped connection's own ping, OUTSIDE the chain. The
// probe is exempt from governance by construction, not by layers agreeing to
// look away (see [HealthCheck]): a tight limiter or an open circuit must not
// report a live backend as dead, and probe traffic must be absent from the
// metrics rather than filtered out of them. Without this method database/sql
// treats a ping as "a connection could be acquired" and never asks the server
// anything — which would report UP while taosAdapter answers and taosd behind
// it is down. A connection without a Pinger answers as database/sql would:
// acquired is all it can prove.
func (g guardedConn) Ping(ctx context.Context) error {
	p, ok := g.base.(driver.Pinger)
	if !ok {
		return nil
	}
	return p.Ping(ctx)
}

// Close delegates to the wrapped connection.
func (g guardedConn) Close() error { return g.base.Close() }

// Begin delegates to the wrapped connection (TDengine has no transactions;
// the underlying Begin reports that).
func (g guardedConn) Begin() (driver.Tx, error) { return g.base.Begin() }

// execContext adapts a driver.Conn that implements driver.ExecerContext.
func execContext(c driver.Conn, ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	e, ok := c.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return e.ExecContext(ctx, query, args)
}

// prepareContext adapts a driver.Conn that implements driver.ConnPrepareContext,
// falling back to Prepare for one that does not.
func prepareContext(c driver.Conn, ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, query)
	}
	return c.Prepare(query)
}

// guardedStmt routes a prepared statement's executions through the slot's
// chain, so a bound-parameter INSERT is limited, broken, retried and observed
// like a text statement. The SQL text is the one the statement was prepared
// with — a bound execution has no other identity to offer.
//
// taosWS's statement type implements only the context-less Exec/Query pair
// (no driver.StmtExecContext / driver.StmtQueryContext), so database/sql
// falls back to them and the caller's context never reaches the driver; an
// execution is declared on log.RootFields() and a timeout on the round cannot
// reach the wire — the driver's own read timeout bounds the exchange. What
// the chain still gives this path is the rate limiter, the breaker, the fault
// layer and every signal the executor emits.
type guardedStmt struct {
	base  driver.Stmt
	slot  *clientSlot
	query string
}

// Exec runs one bound execution under the chain.
func (s guardedStmt) Exec(args []driver.Value) (driver.Result, error) {
	var res driver.Result
	err := s.run("exec", func(context.Context) error {
		var err error
		res, err = s.base.Exec(args)
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// Query runs one bound query under the chain.
func (s guardedStmt) Query(args []driver.Value) (driver.Rows, error) {
	var rows driver.Rows
	err := s.run("query", func(context.Context) error {
		var err error
		rows, err = s.base.Query(args)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// run executes call under the chain, the statement's SQL as its identity and
// the server-reply marking applied to the outcome.
func (s guardedStmt) run(op string, call func(context.Context) error) error {
	ctx := log.RootFields()
	return s.slot.chain.Run(ctx, operation(ctx, s.slot.prop, op, s.query), func(ctx context.Context) error {
		return answerError(call(ctx))
	})
}

// Close delegates to the wrapped statement.
func (s guardedStmt) Close() error { return s.base.Close() }

// NumInput delegates to the wrapped statement.
func (s guardedStmt) NumInput() int { return s.base.NumInput() }

// CheckNamedValue delegates to the wrapped statement's own checker, so the
// driver's parameter validation still decides what a bound value may be; a
// statement without one leaves the conversion to database/sql.
func (s guardedStmt) CheckNamedValue(v *driver.NamedValue) error {
	if c, ok := s.base.(driver.NamedValueChecker); ok {
		return c.CheckNamedValue(v)
	}
	return driver.ErrSkip
}

// queryContext adapts a driver.Conn that implements driver.QueryerContext.
func queryContext(c driver.Conn, ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	q, ok := c.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return q.QueryContext(ctx, query, args)
}

// tdengineSystem is the value the family's db.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const tdengineSystem = "tdengine"

// accessTag is the static log tag for the tdengine access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("tdengine", "access")

// operation is the semantic identity of one TDengine statement. op is the
// statement kind — "exec", "query" or "prepare" — a closed set; stmt is the
// SQL text. The
// family's vocabulary lives in [wire]; this starter supplies only what only it
// knows.
func operation(ctx context.Context, prop traffic.Propagator, op, stmt string) chain.Operation {
	o := chain.DBOp(ctx, prop, tdengineSystem, op, stmt)
	o.Observe.Log.Tag = accessTag
	return o
}
