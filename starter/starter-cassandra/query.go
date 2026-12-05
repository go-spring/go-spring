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

// query.go is the "command seam" concept of this starter: the guarded *Query
// builder every Client.Query/Client.Bind call returns, hollowed into a
// per-query chain. gocql exposes no reject-capable middleware (QueryObserver
// only watches), so the chain is the only seam: the guarded layer builds each
// terminal call's statement identity and runs it under the resilience executor
// (the operation is passed explicitly to the executor, not carried on the
// context), and the adapter layer executes the builder's current *gocql.Query.
// A custom layer may wrap the chain head to modify what a statement does.

package StarterCassandra

import (
	"context"
	"errors"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
)

// InnerQuery is the terminal-execution seam a statement's traffic runs
// through, one chain per query. gocql offers no hook or plugin point, so this
// interface is the ONLY way to modify what happens under the Query builder's
// Exec/Iter/Scan-family methods.
//
// The default chain is the guarded layer over a raw adapter, and the builder's
// embedded InnerQuery is where a custom layer goes: implement this interface
// (embed the head you found to inherit the methods you do not care about), then
// assign your layer over it. The chain under the layer keeps doing its job —
// the executor still protects every call.
//
// Release follows the chain protocol: every layer takes away its OWN
// resources and passes the flag to the layer under it. A query holds no
// resource, so every layer's Release is a pass-through — the instance the
// chain bottoms out in is the SESSION, released by [Client.Close].
type InnerQuery interface {
	// Exec executes the statement synchronously.
	Exec(ctx context.Context) error
	// Iter executes the query and returns the first page's iterator.
	Iter(ctx context.Context) *gocql.Iter
	// Scan executes the query and scans the first row.
	Scan(ctx context.Context, dest ...any) error
	// ScanCAS executes a light-weight transaction and scans the first row.
	ScanCAS(ctx context.Context, dest ...any) (bool, error)
	// MapScan executes the query and scans the first row into a map.
	MapScan(ctx context.Context, m map[string]any) error
	// MapScanCAS executes a light-weight transaction and scans the first row
	// into a map.
	MapScanCAS(ctx context.Context, m map[string]any) (bool, error)
	// Release releases the layer's own resources, then hands releaseRaw to
	// the layer under it.
	Release(releaseRaw bool) error
}

// RawQuery is the adapter layer at the tail of a query's chain: it reads the
// builder's CURRENT *gocql.Query (WithContext replaces the raw object, so a
// pointer captured at construction would go stale) and executes the terminal
// call with the context the layers above derived. It holds no resource of its
// own — see [InnerQuery] for why its Release is a pass-through.
type RawQuery struct {
	q *Query
}

// NewRawQuery wraps a query builder as the [InnerQuery] tail of its chain.
func NewRawQuery(q *Query) *RawQuery { return &RawQuery{q: q} }

// Release is the protocol's pass-through: a query holds no resource; the
// session — the instance every query bottoms out in — is released by
// [Client.Close].
func (r *RawQuery) Release(bool) error { return nil }

func (r *RawQuery) Exec(ctx context.Context) error {
	return r.q.raw.WithContext(ctx).Exec()
}

func (r *RawQuery) Iter(ctx context.Context) *gocql.Iter {
	return r.q.raw.WithContext(ctx).Iter()
}

func (r *RawQuery) Scan(ctx context.Context, dest ...any) error {
	return r.q.raw.WithContext(ctx).Scan(dest...)
}

func (r *RawQuery) ScanCAS(ctx context.Context, dest ...any) (bool, error) {
	return r.q.raw.WithContext(ctx).ScanCAS(dest...)
}

func (r *RawQuery) MapScan(ctx context.Context, m map[string]any) error {
	return r.q.raw.WithContext(ctx).MapScan(m)
}

func (r *RawQuery) MapScanCAS(ctx context.Context, m map[string]any) (bool, error) {
	return r.q.raw.WithContext(ctx).MapScanCAS(m)
}

// GuardQuery is the guarded layer: it builds each terminal call's semantic
// identity — op ("exec" for Exec, "query" for the read family) and stmt, the
// statement — and runs the call under the resilience executor, which applies
// rate limiting, breaking and bulkheading — and emits the statement's span,
// metrics and access log from the one point that sees the whole call, retries
// included. The identity is built here and passed EXPLICITLY to the executor
// rather than carried on the context. One instance is built per client in
// [NewClient] and shared by every query's chain; its executor's lifetime is the
// session's, so the executor is closed by [Client.Close], not here.
// [NewGuardQuery] builds it.
type GuardQuery struct {
	exec    chain.Executor
	service string // the governance label the executor was built for
	next    InnerQuery
	stmt    string
	prop    traffic.Propagator
}

// NewGuardQuery builds the guarded layer over next, supplying stmt as the
// statement's identity and running every terminal call under exec. service is
// the label exec was built for; each call states it on its operation so a layer
// outside exec (the fault layer) matches the same service.
func NewGuardQuery(next InnerQuery, exec chain.Executor, service, stmt string, prop traffic.Propagator) *GuardQuery {
	return &GuardQuery{exec: exec, service: service, next: next, stmt: stmt, prop: prop}
}

// op builds one call's identity with the service label, the single place the
// label is attached. The traffic class is recorded from ctx at construction.
func (g *GuardQuery) op(ctx context.Context, kind string) chain.Operation {
	o := operation(ctx, g.prop, kind, g.stmt)
	o.Service = g.service
	return o
}

// Release hands releaseRaw to the layer under it — the executor is shared by
// every query of the client and closed with the session (see [Client.Close]),
// so this layer has nothing of its own to take away.
func (g *GuardQuery) Release(releaseRaw bool) error { return g.next.Release(releaseRaw) }

// queryOptions is the business-error declaration every terminal call shares:
// "no rows" and a CQL client-side verdict are normal outcomes, returned
// verbatim but counted against neither the breaker nor the retry schedule.
var queryOptions = []chain.RunOption{
	chain.AsSuccess(gocql.ErrNotFound),
	chain.AnswerIf(isClientQueryError),
	chain.RetryOn(isRetryableQueryError),
}

// isRetryableQueryError reports whether the CQL protocol classifies the failure
// as transient: the node could not serve this attempt but another may succeed
// (unavailable, overloaded, a coordinator still bootstrapping, a read/write
// timeout or failure, a partially-applied CAS). Client verdicts and transport
// errors are not retried.
func isRetryableQueryError(err error) bool {
	var re gocql.RequestError
	if !errors.As(err, &re) {
		return false
	}
	switch re.Code() {
	case gocql.ErrCodeUnavailable, gocql.ErrCodeOverloaded, gocql.ErrCodeBootstrapping,
		gocql.ErrCodeWriteTimeout, gocql.ErrCodeReadTimeout, gocql.ErrCodeReadFailure,
		gocql.ErrCodeWriteFailure, gocql.ErrCodeCASWriteUnknown:
		return true
	default:
		return false
	}
}

func (g *GuardQuery) Exec(ctx context.Context) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx, "exec"),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) { return struct{}{}, g.next.Exec(ctx) },
		queryOptions...)
	return err
}

func (g *GuardQuery) Iter(ctx context.Context) *gocql.Iter {
	it, _ := chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (*gocql.Iter, error) { return g.next.Iter(ctx), nil },
		queryOptions...)
	return it
}

func (g *GuardQuery) Scan(ctx context.Context, dest ...any) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) {
			return struct{}{}, g.next.Scan(ctx, dest...)
		},
		queryOptions...)
	return err
}

func (g *GuardQuery) ScanCAS(ctx context.Context, dest ...any) (bool, error) {
	return chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (bool, error) { return g.next.ScanCAS(ctx, dest...) },
		queryOptions...)
}

func (g *GuardQuery) MapScan(ctx context.Context, m map[string]any) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) { return struct{}{}, g.next.MapScan(ctx, m) },
		queryOptions...)
	return err
}

func (g *GuardQuery) MapScanCAS(ctx context.Context, m map[string]any) (bool, error) {
	return chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (bool, error) { return g.next.MapScanCAS(ctx, m) },
		queryOptions...)
}

// isClientQueryError reports whether Cassandra gave a DEFINITE verdict on the
// request itself — the CQL protocol's client-side error codes — rather than a
// condition of the cluster. Those must neither trip the breaker nor trigger a
// retry; unavailable/overloaded/timeout/failure codes and transport errors stay
// downstream faults. Codes follow the native protocol spec (section 8).
func isClientQueryError(err error) bool {
	var re gocql.RequestError
	if !errors.As(err, &re) {
		return false
	}
	switch re.Code() {
	case gocql.ErrCodeProtocol, gocql.ErrCodeCredentials,
		gocql.ErrCodeSyntax, gocql.ErrCodeUnauthorized, gocql.ErrCodeInvalid,
		gocql.ErrCodeConfig, gocql.ErrCodeAlreadyExists:
		return true
	default:
		// Server error, unavailable, overloaded, bootstrapping, truncate,
		// read/write timeout and failure, function failure, CDC failure,
		// CAS-write-unknown, unprepared: the cluster did not serve us.
		return false
	}
}

// Query is the guarded statement builder every Client.Query/Bind call
// returns: its execution methods (Exec, Iter, Scan, ScanCAS, MapScan,
// MapScanCAS) run through the per-query [InnerQuery] chain instead of the raw
// statement. Nothing is embedded — an embedded *gocql.Query would promote the
// raw Exec/Iter and every configurator would hand back the raw type, so a
// chain of Consistency(...).PageSize(...).Exec() would slip off the guard
// without a sign. The configurators are therefore forwarded here and each
// returns the wrapper, so chaining stays guarded; the sub-APIs this type does
// not forward are reached through [Query.Raw], which is neither governed nor
// observed.
//
// [InnerQuery] stays embedded on purpose: it is the chain the terminal calls
// run through, not a driver method.
type Query struct {
	// raw is the driver statement the adapter layer executes (see [RawQuery]).
	raw *gocql.Query
	// InnerQuery is the chain this statement's terminal calls run through;
	// reorganize it by wrapping the head in a layer of your own (see
	// [InnerQuery]). Build-time only — write it before the statement executes.
	InnerQuery
	// stmt is the CQL text, retained for the identity declaration.
	stmt string
}

// Raw returns the underlying driver statement. Calls on it bypass governance
// and observability entirely.
func (q *Query) Raw() *gocql.Query { return q.raw }

// WithContext attaches ctx to the query (the executor derives the per-attempt
// timeout from it) and stays on the guarded wrapper.
func (q *Query) WithContext(ctx context.Context) *Query {
	q.raw = q.raw.WithContext(ctx)
	return q
}

// Bind binds positional values and stays on the guarded wrapper.
func (q *Query) Bind(v ...any) *Query {
	q.raw = q.raw.Bind(v...)
	return q
}

// Consistency sets the consistency level and stays on the guarded wrapper.
func (q *Query) Consistency(c gocql.Consistency) *Query {
	q.raw = q.raw.Consistency(c)
	return q
}

// SerialConsistency sets the serial consistency level and stays on the
// guarded wrapper.
func (q *Query) SerialConsistency(c gocql.SerialConsistency) *Query {
	q.raw = q.raw.SerialConsistency(c)
	return q
}

// CustomPayload sets the custom payload and stays on the guarded wrapper.
func (q *Query) CustomPayload(p map[string][]byte) *Query {
	q.raw = q.raw.CustomPayload(p)
	return q
}

// Trace sets the tracer and stays on the guarded wrapper.
func (q *Query) Trace(trace gocql.Tracer) *Query {
	q.raw = q.raw.Trace(trace)
	return q
}

// Observer sets the query observer and stays on the guarded wrapper.
func (q *Query) Observer(observer gocql.QueryObserver) *Query {
	q.raw = q.raw.Observer(observer)
	return q
}

// PageSize sets the page size and stays on the guarded wrapper.
func (q *Query) PageSize(n int) *Query {
	q.raw = q.raw.PageSize(n)
	return q
}

// Prefetch sets the prefetch fraction and stays on the guarded wrapper.
func (q *Query) Prefetch(p float64) *Query {
	q.raw = q.raw.Prefetch(p)
	return q
}

// DefaultTimestamp toggles the driver's default timestamp and stays on the
// guarded wrapper.
func (q *Query) DefaultTimestamp(enable bool) *Query {
	q.raw = q.raw.DefaultTimestamp(enable)
	return q
}

// WithTimestamp sets the write timestamp and stays on the guarded wrapper.
func (q *Query) WithTimestamp(timestamp int64) *Query {
	q.raw = q.raw.WithTimestamp(timestamp)
	return q
}

// RoutingKey sets the routing key and stays on the guarded wrapper.
func (q *Query) RoutingKey(routingKey []byte) *Query {
	q.raw = q.raw.RoutingKey(routingKey)
	return q
}

// RetryPolicy sets gocql's own retry policy and stays on the guarded wrapper.
// This is the driver's per-attempt retry, below the governance rounds.
func (q *Query) RetryPolicy(r gocql.RetryPolicy) *Query {
	q.raw = q.raw.RetryPolicy(r)
	return q
}

// SetSpeculativeExecutionPolicy sets gocql's speculative execution policy.
func (q *Query) SetSpeculativeExecutionPolicy(sp gocql.SpeculativeExecutionPolicy) {
	q.raw.SetSpeculativeExecutionPolicy(sp)
}

// Idempotent marks the statement idempotent and stays on the guarded wrapper.
func (q *Query) Idempotent(value bool) *Query {
	q.raw = q.raw.Idempotent(value)
	return q
}

// PageState sets the paging state and stays on the guarded wrapper.
func (q *Query) PageState(state []byte) *Query {
	q.raw = q.raw.PageState(state)
	return q
}

// NoSkipMetadata forces the result metadata to be sent and stays on the
// guarded wrapper.
func (q *Query) NoSkipMetadata() *Query {
	q.raw = q.raw.NoSkipMetadata()
	return q
}

// Keyspace returns the keyspace the statement targets.
func (q *Query) Keyspace() string { return q.raw.Keyspace() }

// Table returns the table the statement targets.
func (q *Query) Table() string { return q.raw.Table() }

// GetRoutingKey returns the routing key.
func (q *Query) GetRoutingKey() ([]byte, error) { return q.raw.GetRoutingKey() }

// IsIdempotent reports whether the statement is marked idempotent.
func (q *Query) IsIdempotent() bool { return q.raw.IsIdempotent() }

// GetConsistency returns the statement's consistency level.
func (q *Query) GetConsistency() gocql.Consistency { return q.raw.GetConsistency() }

// Exec executes the statement synchronously through the chain. On rejection
// (rate-limit or open circuit) the statement is never attempted.
func (q *Query) Exec() error { return q.InnerQuery.Exec(q.context()) }

// Iter executes the query and returns the first page's iterator through the
// chain. Flow control applies (a rate-limited or open-circuit call never
// reaches the cluster); the iterator's own error surfaces to the caller on
// Scan/Close as usual, because gocql offers no exported way to read it before
// then. Subsequent page fetches happen inside the returned *gocql.Iter and
// are not additionally guarded (the same statement-level fidelity as the
// database/sql starters).
func (q *Query) Iter() *gocql.Iter { return q.InnerQuery.Iter(q.context()) }

// Scan executes the query and scans the first row through the chain.
func (q *Query) Scan(dest ...any) error { return q.InnerQuery.Scan(q.context(), dest...) }

// ScanCAS executes a light-weight transaction and scans the first row through
// the chain.
func (q *Query) ScanCAS(dest ...any) (bool, error) {
	return q.InnerQuery.ScanCAS(q.context(), dest...)
}

// MapScan executes the query and scans the first row into a map through the
// chain.
func (q *Query) MapScan(m map[string]any) error { return q.InnerQuery.MapScan(q.context(), m) }

// MapScanCAS executes a light-weight transaction and scans the first row into
// a map through the chain.
func (q *Query) MapScanCAS(m map[string]any) (bool, error) {
	return q.InnerQuery.MapScanCAS(q.context(), m)
}

// context returns the query's context; gocql already defaults to background
// when none was attached.
func (q *Query) context() context.Context { return q.raw.Context() }
