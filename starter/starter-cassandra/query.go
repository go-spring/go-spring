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

// query.go is the "command seam" concept of this starter: the [Query] handle
// every Client.Query/Client.Bind call returns, the per-statement chain behind
// it, and the two layers that chain is made of.
//
// gocql exposes no reject-capable middleware (QueryObserver only watches), so
// the chain is the only seam: the guarded layer builds each terminal call's
// statement identity and runs it under the resilience executor (the operation
// is passed explicitly to the executor, not carried on the context), and the
// tail ([RawQuery]) executes the statement state it owns. The builder shares
// that state with the tail, so the dependency runs one way.
//
// The public surface of [Query] is curated, not a gocql mirror: the terminals
// are ctx-first, the configurators are the per-statement knobs applications
// actually need, and nothing else is reachable — there is no raw escape hatch.
// The driver statement stays private so no call can slip past the chain.

package StarterCassandra

import (
	"context"
	"errors"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
)

// PageIter is one page of a statement's result: a response the driver has
// already buffered, whose methods issue no network by themselves. It is the
// unit the governed chain covers — [Query.Iter] drives one PageIter per page,
// each through its own chain call, so no page escapes governance. It is
// implemented by *gocql.Iter; the interface exists so the multi-page
// [Iterator] can be driven (and tested) without a live cluster.
type PageIter interface {
	// Scan scans the next row of the page into dest.
	Scan(dest ...any) bool
	// NumRows reports the rows buffered in this page.
	NumRows() int
	// PageState reports the paging state of the NEXT page, nil when this is
	// the last page.
	PageState() []byte
	// Columns reports the page's column metadata.
	Columns() []gocql.ColumnInfo
	// Close releases the page and reports the execution error carried by it.
	Close() error
}

// InnerQuery is the terminal-execution seam a statement's traffic runs
// through, one chain per query. gocql offers no hook or plugin point, so this
// interface is the ONLY way to modify what happens under the Query builder's
// terminal methods.
//
// The default chain is the guarded layer over a raw adapter, and
// [Client.SetQueryWrapper] is where a custom layer goes: implement this interface
// (embed the head you are handed to inherit the methods you do not care about)
// and return your layer wrapping it. The wrapper is held by the client, so
// every statement that client creates carries it. The chain under the layer
// keeps doing its job — the executor still protects every call. The chain is
// per-call and its layers hold no resources of their own, so it has no
// Release; the session — the instance every query bottoms out in — is
// released by [Client.Close].
type InnerQuery interface {
	// Exec executes the statement synchronously.
	Exec(ctx context.Context) error
	// Iter executes the query and returns ONE page with gocql's auto-paging
	// disabled (the caller's PageState switch does that). The page never
	// issues a request of its own, and a page-level failure is returned HERE —
	// the tail closes an empty error page to surface it — so the governed call
	// sees the error instead of hiding it inside the iterator.
	Iter(ctx context.Context) (PageIter, error)
	// Scan executes the query and scans the first row.
	Scan(ctx context.Context, dest ...any) error
	// ScanCAS executes a light-weight transaction and scans the first row.
	ScanCAS(ctx context.Context, dest ...any) (bool, error)
	// MapScan executes the query and scans the first row into a map.
	MapScan(ctx context.Context, m map[string]any) error
	// MapScanCAS executes a light-weight transaction and scans the first row
	// into a map.
	MapScanCAS(ctx context.Context, m map[string]any) (bool, error)
}

// Query is the statement handle every Client.Query/Bind call returns: its
// execution methods (Exec, Iter, Scan, ScanCAS, MapScan, MapScanCAS) run
// through the per-query [InnerQuery] chain instead of the raw statement.
// The driver statement is not embedded — an embedded *gocql.Query would
// promote the raw Exec/Iter and every configurator would hand back the raw
// type, so a chain of Consistency(...).PageSize(...).Exec(ctx) would slip off
// the guard without a sign. The configurators are therefore forwarded here and
// each returns the wrapper, so chaining stays guarded.
//
// The surface is curated, not a wholesale gocql mirror. Kept:
//   - the six ctx-first terminals;
//   - the per-statement knobs applications actually need: Consistency,
//     SerialConsistency, PageSize, PageState, WithTimestamp, Idempotent.
//
// Everything else — traces, observers, custom payloads, routing keys,
// speculative execution, the driver's own retry policy, metadata getters — is
// deliberately absent: the driver statement is private, so those capabilities
// are not reachable and no call can bypass the chain. RetryPolicy is absent for
// a second reason too: retries belong to the governance layer alone, and
// gocql's driver retry is left at its zero value (none).
//
// Retry eligibility by terminal: read terminals (Iter, Scan, MapScan) follow
// the configured retry policy; a write executed through Exec is never retried
// unless Idempotent(true) was set; the CAS terminals (ScanCAS, MapScanCAS) are
// never retried, because a retry can turn an applied write into an
// applied=false verdict.
//
// A custom layer is configured once on the client ([Client.SetQueryWrapper]) and is
// installed over every statement chain the client assembles; the chain is
// private and cannot be replaced afterwards.
//
// A handle is per-call and not safe for concurrent use: configure it, execute
// it, then drop it.
type Query struct {
	// state is the statement state, shared with the chain tail: configurators
	// mutate it here, the tail executes it. It is a named field rather than an
	// embedded one so the tail's terminal methods are NOT promoted onto the
	// builder — a missing forwarder stays a compile error instead of silently
	// running past the chain.
	state *RawQuery
	// chain is the execution chain this statement's terminal calls run through;
	// it is assembled by the client (the guarded layer over the raw tail,
	// wrapped by the client's query wrapper when one is configured).
	chain InnerQuery
	// pageState is the paging state the statement STARTS from (zero for the
	// first page). [Query.Iter] owns the states after that; it is tracked here
	// because gocql exposes no getter for the statement's current state.
	pageState []byte
	// idempotent is the caller's explicit idempotency assertion set by
	// [Query.Idempotent]. It decides whether Exec may be retried by the
	// governance layer: without it a write is never repeated.
	idempotent bool
	// retryWrites is the instance's retry-writes opt-in, carried from the
	// client; it opens the same retry permission as [Query.Idempotent].
	retryWrites bool
}

// Consistency sets the consistency level and stays on the guarded wrapper.
func (q *Query) Consistency(c gocql.Consistency) *Query {
	q.state.raw = q.state.raw.Consistency(c)
	return q
}

// SerialConsistency sets the serial consistency level (used by LWT/CAS
// statements) and stays on the guarded wrapper.
func (q *Query) SerialConsistency(c gocql.SerialConsistency) *Query {
	q.state.raw = q.state.raw.SerialConsistency(c)
	return q
}

// PageSize sets the page size and stays on the guarded wrapper.
func (q *Query) PageSize(n int) *Query {
	q.state.raw = q.state.raw.PageSize(n)
	return q
}

// PageState sets the paging state and stays on the guarded wrapper.
func (q *Query) PageState(state []byte) *Query {
	q.state.raw = q.state.raw.PageState(state)
	q.pageState = state
	return q
}

// WithTimestamp sets the write timestamp and stays on the guarded wrapper.
func (q *Query) WithTimestamp(timestamp int64) *Query {
	q.state.raw = q.state.raw.WithTimestamp(timestamp)
	return q
}

// Idempotent marks the statement idempotent and stays on the guarded wrapper.
// It is the per-statement opt-in for retrying writes: Exec is never retried
// unless Idempotent(true) was set or the instance set retry-writes (read
// terminals are idempotent by nature and CAS is never retried). The driver flag
// is still forwarded for gocql's own bookkeeping.
func (q *Query) Idempotent(value bool) *Query {
	q.idempotent = value
	q.state.raw = q.state.raw.Idempotent(value)
	return q
}

// Exec executes the statement synchronously through the chain. On rejection
// (rate-limit or open circuit) the statement is never attempted. Retry is
// off unless [Query.Idempotent] marked the statement idempotent or the instance
// set retry-writes: a write whose reply was lost may already have landed.
func (q *Query) Exec(ctx context.Context) error {
	if !q.idempotent && !q.retryWrites {
		ctx = resilience.NoRetry(ctx)
	}
	return q.chain.Exec(ctx)
}

// Iter executes the statement's first page through the chain — one governed
// call — and returns an [Iterator] that fetches every further page as its own
// governed call. Auto-paging is switched off (PageState), so no page ever
// issues an ungoverned background request: each page is a real downstream
// request under the same limiter, breaker, retry schedule, timeout and
// observability as the first.
//
// The ctx given here governs the WHOLE iteration: every page fetch runs under
// it (each with its own governance timeout), so cancelling it stops the stream.
//
// A rejection (rate-limit or open circuit) of the first page yields a nil
// iterator and the rejection error; the statement is never attempted. A
// failure of a later page surfaces from Scan (false) and Close (the error).
func (q *Query) Iter(ctx context.Context) (*Iterator, error) {
	it := &Iterator{
		ctx: ctx,
		fetch: func(pctx context.Context, pageState []byte) (PageIter, error) {
			// PageState switches gocql's auto-paging off for this page; it is
			// set on every fetch, nil included, because the flag lives with it.
			q.state.raw = q.state.raw.PageState(pageState)
			return q.chain.Iter(pctx)
		},
		pageState: q.pageState,
	}
	if !it.load() {
		if it.err != nil {
			return nil, it.err
		}
	}
	return it, nil
}

// Iterator is the multi-page result handle [Query.Iter] returns. It drives one
// [PageIter] at a time: rows are scanned from the page already buffered, and
// only when that page is exhausted does it run the next governed call for the
// next page. It is per-call and not safe for concurrent use.
//
// Every page is one chain call, so governance sees each real request: a page
// failure counts against the breaker, is retried by the same schedule (paging
// reads are idempotent) and emits its own span/metrics. The page boundary is
// therefore also the granularity of rate-limit charging — a large scan spends
// one permit per page.
type Iterator struct {
	ctx   context.Context
	fetch func(ctx context.Context, pageState []byte) (PageIter, error)

	iter      PageIter
	pageState []byte
	remain    int
	finished  bool
	err       error
}

// load advances to the next page. It returns false when the stream is
// exhausted or a fetch failed (the failure is recorded on the iterator).
// Closing the exhausted page before fetching the next one releases it without
// any network: PageState was already read from the buffered response.
func (it *Iterator) load() bool {
	if it.finished {
		return false
	}
	if it.iter != nil {
		// gocql reports the last page with an EMPTY (not nil) paging state, so
		// the length is what decides "no more pages"; a nil comparison would
		// loop back to page one.
		it.pageState = it.iter.PageState()
		_ = it.iter.Close()
		it.iter = nil
		if len(it.pageState) == 0 {
			it.finished = true
			return false
		}
	}
	iter, err := it.fetch(it.ctx, it.pageState)
	if err != nil {
		it.err = err
		it.finished = true
		return false
	}
	it.iter = iter
	it.remain = iter.NumRows()
	return true
}

// Scan scans the next row, fetching the next page (through its own governed
// call) when the current one is exhausted. It returns false at the end of the
// stream; the terminal error is then returned by [Iterator.Close], as with
// gocql.
func (it *Iterator) Scan(dest ...any) bool {
	for it.remain == 0 {
		if !it.load() {
			return false
		}
	}
	if !it.iter.Scan(dest...) {
		// A scan error is client-side (a type mismatch), never a downstream
		// fault: it ends the stream and surfaces from Close.
		it.err = it.iter.Close()
		it.finished = true
		return false
	}
	it.remain--
	return true
}

// Close releases the current page and returns the iteration's terminal error:
// a failed page fetch, a scan error, or the error carried by the last page.
func (it *Iterator) Close() error {
	if it.iter != nil {
		if err := it.iter.Close(); err != nil && it.err == nil {
			it.err = err
		}
		it.iter = nil
	}
	it.finished = true
	return it.err
}

// Columns reports the current page's column metadata (nil once no page is
// buffered). Scan before reading it if the first page is empty.
func (it *Iterator) Columns() []gocql.ColumnInfo {
	if it.iter == nil {
		return nil
	}
	return it.iter.Columns()
}

// NumRows reports the rows buffered in the CURRENT page, updating when the
// iterator moves to the next page.
func (it *Iterator) NumRows() int {
	if it.iter == nil {
		return 0
	}
	return it.iter.NumRows()
}

// Scan executes the query and scans the first row through the chain. It is a
// read terminal, so it stays retryable regardless of [Query.Idempotent].
func (q *Query) Scan(ctx context.Context, dest ...any) error { return q.chain.Scan(ctx, dest...) }

// ScanCAS executes a light-weight transaction and scans the first row through
// the chain. CAS is never retried: a retry can turn an applied write into an
// applied=false verdict (the condition no longer holds on the second attempt).
func (q *Query) ScanCAS(ctx context.Context, dest ...any) (bool, error) {
	return q.chain.ScanCAS(resilience.NoRetry(ctx), dest...)
}

// MapScan executes the query and scans the first row into a map through the
// chain. It is a read terminal, so it stays retryable regardless of
// [Query.Idempotent].
func (q *Query) MapScan(ctx context.Context, m map[string]any) error {
	return q.chain.MapScan(ctx, m)
}

// MapScanCAS executes a light-weight transaction and scans the first row into a
// map through the chain. CAS is never retried, for the reason [Query.ScanCAS]
// gives.
func (q *Query) MapScanCAS(ctx context.Context, m map[string]any) (bool, error) {
	return q.chain.MapScanCAS(resilience.NoRetry(ctx), m)
}

// RawQuery owns a statement's driver state and is the tail of its chain: it
// holds the raw *gocql.Query and executes terminal calls with the context the
// layers above derived. [Query] shares this node with the chain, so
// configurators mutate the very statement the tail executes — the tail needs no
// reference back to the builder, and the dependency chain runs one way
// outward-in.
//
// It holds no resource of its own beyond the driver statement: the session —
// the instance every statement bottoms out in — is released by [Client.Close].
type RawQuery struct {
	raw *gocql.Query
}

// NewRawQuery wraps a driver statement as the [InnerQuery] tail of its chain.
func NewRawQuery(raw *gocql.Query) *RawQuery { return &RawQuery{raw: raw} }

func (r *RawQuery) Exec(ctx context.Context) error {
	return r.raw.WithContext(ctx).Exec()
}

// Iter executes ONE page. The caller has set PageState (even nil), which
// switches gocql's auto-paging off, so the returned page never fetches on its
// own. An empty page is closed here: an error page carries zero rows and no
// paging state, so closing it surfaces the failure inside the governed call —
// where the breaker, retry schedule and observability can see it — instead of
// leaving it in the iterator for the caller to find later.
func (r *RawQuery) Iter(ctx context.Context) (PageIter, error) {
	iter := r.raw.WithContext(ctx).Iter()
	if iter.NumRows() == 0 && len(iter.PageState()) == 0 {
		if err := iter.Close(); err != nil {
			return nil, err
		}
	}
	return iter, nil
}

func (r *RawQuery) Scan(ctx context.Context, dest ...any) error {
	return r.raw.WithContext(ctx).Scan(dest...)
}

func (r *RawQuery) ScanCAS(ctx context.Context, dest ...any) (bool, error) {
	return r.raw.WithContext(ctx).ScanCAS(dest...)
}

func (r *RawQuery) MapScan(ctx context.Context, m map[string]any) error {
	return r.raw.WithContext(ctx).MapScan(m)
}

func (r *RawQuery) MapScanCAS(ctx context.Context, m map[string]any) (bool, error) {
	return r.raw.WithContext(ctx).MapScanCAS(m)
}

// GuardQuery is the guarded layer: it builds each terminal call's semantic
// identity — op ("exec" for Exec, "query" for the read family) and stmt, the
// statement — and runs the call under the resilience executor, which applies
// rate limiting, breaking and bulkheading — and emits the statement's span,
// metrics and access log from the one point that sees the whole call, retries
// included. The identity is built here and passed EXPLICITLY to the executor
// rather than carried on the context. One instance is built per statement in
// [Client.Query]/[Client.Bind]; its executor's lifetime is the session's, so
// the executor is closed by [Client.Close], not here. [NewGuardQuery] builds it.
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

// op builds one call's identity: chain.DBOp supplies the family vocabulary
// (db.* labels, the bounded/open split, statement truncation) and the traffic
// class from ctx; this starter adds its access-log tag and the service label.
func (g *GuardQuery) op(ctx context.Context, kind string) chain.Operation {
	o := chain.DBOp(ctx, g.prop, cassandraSystem, kind, g.stmt)
	o.Observe.Log.Tag = accessTag
	o.Service = g.service
	return o
}

func (g *GuardQuery) Exec(ctx context.Context) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx, "exec"),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) { return struct{}{}, g.next.Exec(ctx) },
		callOptions...)
	return err
}

func (g *GuardQuery) Iter(ctx context.Context) (PageIter, error) {
	return chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (PageIter, error) { return g.next.Iter(ctx) },
		callOptions...)
}

func (g *GuardQuery) Scan(ctx context.Context, dest ...any) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) {
			return struct{}{}, g.next.Scan(ctx, dest...)
		},
		callOptions...)
	return err
}

func (g *GuardQuery) ScanCAS(ctx context.Context, dest ...any) (bool, error) {
	return chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (bool, error) { return g.next.ScanCAS(ctx, dest...) },
		callOptions...)
}

func (g *GuardQuery) MapScan(ctx context.Context, m map[string]any) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) { return struct{}{}, g.next.MapScan(ctx, m) },
		callOptions...)
	return err
}

func (g *GuardQuery) MapScanCAS(ctx context.Context, m map[string]any) (bool, error) {
	return chain.Run(ctx, g.exec, g.op(ctx, "query"),
		func(ctx context.Context, _ chain.Peer) (bool, error) { return g.next.MapScanCAS(ctx, m) },
		callOptions...)
}

// callOptions is the business-error declaration the statement and batch chains
// share: "no rows" and a CQL client-side verdict are normal outcomes, returned
// verbatim but counted against neither the breaker nor the retry schedule.
var callOptions = []chain.RunOption{
	chain.AsSuccess(gocql.ErrNotFound),
	chain.AnswerIf(isClientQueryError),
	chain.RetryOn(isRetryableQueryError),
}

// isRetryableQueryError reports whether the CQL protocol classifies the failure
// as transient: the node could not serve this attempt but another may succeed
// (unavailable, overloaded, a coordinator still bootstrapping, a read/write
// timeout or failure). Client verdicts are not retried; transport errors are
// the chain's default net-error class. Either class only takes effect when the
// caller did not mark the call NoRetry — read terminals and Idempotent(true)
// Exec allow retry, plain writes, batches and CAS do not.
//
// ErrCodeCASWriteUnknown is deliberately NOT retryable: the first attempt may
// have been applied, and retrying the same CAS would find the condition no
// longer holds and report applied=false — a "not applied" verdict for a write
// that landed. The CAS terminals also mark their call NoRetry, so no CAS
// outcome is ever repeated; the caller resolves the unknown outcome by reading
// back, and the error still counts as a downstream fault.
func isRetryableQueryError(err error) bool {
	var re gocql.RequestError
	if !errors.As(err, &re) {
		return false
	}
	switch re.Code() {
	case gocql.ErrCodeUnavailable, gocql.ErrCodeOverloaded,
		gocql.ErrCodeBootstrapping, gocql.ErrCodeWriteTimeout,
		gocql.ErrCodeReadTimeout, gocql.ErrCodeReadFailure,
		gocql.ErrCodeWriteFailure:
		return true
	default:
		return false
	}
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
		gocql.ErrCodeSyntax, gocql.ErrCodeUnauthorized,
		gocql.ErrCodeInvalid, gocql.ErrCodeConfig,
		gocql.ErrCodeAlreadyExists:
		return true
	default:
		// Server error, unavailable, overloaded, bootstrapping, truncate,
		// read/write timeout and failure, function failure, CDC failure,
		// CAS-write-unknown, unprepared: the cluster did not serve us.
		return false
	}
}
