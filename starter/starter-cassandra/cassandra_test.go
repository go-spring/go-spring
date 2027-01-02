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

package StarterCassandra

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	observability "go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
)

// testProp is the process traffic convention these fixtures run under.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// newTestRuntime builds a runtime over an unarmed resilience manager
// and an empty fault injector — the container-supplied facilities a Client is
// assembled with.
func newTestRuntime(t *testing.T) *outbound.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	ctr := &outbound.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		ClientFault: clientfault.NewManager(),
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	return ctr
}

// TestParseConsistency covers the config-string mapping, including the
// default and the rejection of unknown values.
func TestParseConsistency(t *testing.T) {
	cases := map[string]gocql.Consistency{
		"":             gocql.LocalQuorum,
		"local-quorum": gocql.LocalQuorum,
		"local-one":    gocql.LocalOne,
		"one":          gocql.One,
		"quorum":       gocql.Quorum,
		"all":          gocql.All,
		"any":          gocql.Any,
		"two":          gocql.Two,
		"three":        gocql.Three,
		"each-quorum":  gocql.EachQuorum,
	}
	for s, want := range cases {
		got, err := parseConsistency(s)
		assert.Error(t, err).Nil()
		assert.That(t, got).Equal(want)
	}
	_, err := parseConsistency("bogus")
	assert.That(t, err != nil).True()
}

// --- chain (transparent per-statement resilience via the per-query chain) ---

// ctxKey is the context key the chain tests use to prove the caller's values
// survive the chain's round-context derivation.
type ctxKey struct{}

// fakeTail is a scripted InnerQuery tail: it counts executions per terminal,
// records the context it ran with and answers from a settable error. It stands
// in for the raw adapter so chain tests need no live Cassandra cluster.
type fakeTail struct {
	execs           int
	iterExecs       int
	scanExecs       int
	scanCASExecs    int
	mapScanExecs    int
	mapScanCASExecs int
	ctx             context.Context
	err             error
}

func (f *fakeTail) Exec(ctx context.Context) error {
	f.execs++
	f.ctx = ctx
	return f.err
}

func (f *fakeTail) Iter(context.Context) (PageIter, error) {
	f.iterExecs++
	return nil, f.err
}

func (f *fakeTail) Scan(context.Context, ...any) error {
	f.scanExecs++
	return f.err
}

func (f *fakeTail) ScanCAS(context.Context, ...any) (bool, error) {
	f.scanCASExecs++
	return false, f.err
}

func (f *fakeTail) MapScan(context.Context, map[string]any) error {
	f.mapScanExecs++
	return f.err
}

func (f *fakeTail) MapScanCAS(context.Context, map[string]any) (bool, error) {
	f.mapScanCASExecs++
	return false, f.err
}

// opName reads the db.operation attribute of an operation the guarded layer
// passed explicitly to the executor.
func opName(op chain.Operation) string {
	for _, kv := range op.Observe.Metric.Attrs {
		if string(kv.Key) == "db.operation" {
			return kv.Value.AsString()
		}
	}
	return ""
}

// captureExec records the operation each call carries and delegates to the
// wrapped executor, so the chain tests can assert the identity reaches the
// executor explicitly rather than through the context.
type captureExec struct {
	next chain.Executor
	ops  []string
}

func (c *captureExec) Execute(ctx context.Context, op chain.Operation, rec *chain.Recorder, fn chain.RoundFunc) error {
	c.ops = append(c.ops, opName(op))
	return c.next.Execute(ctx, op, rec, fn)
}
func (c *captureExec) Close() error { return c.next.Close() }

// newGuardedExec builds a manager-owned executor, wrapped by the resilience
// observe layer exactly as the container wiring does.
func newGuardedExec(t *testing.T, p ratelimit.Policy) chain.Executor {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "cassandra:test",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy:      p,
		}},
	}}})).Nil()
	inner := m.Wrap("svc", nil, resilience.TimeoutRetry{})
	return observability.WrapClientExecutor(inner, "cassandra", "cassandra:test", nil)
}

// newRetryExec builds a manager-owned executor with a retry rule allowing
// maxRetries for the test service, so tests can assert which calls the wrapper
// keeps out of the retry loop.
func newRetryExec(t *testing.T, maxRetries int) chain.Executor {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "cassandra:test",
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: maxRetries}},
		}},
	}}})).Nil()
	return m.Wrap("svc", nil, resilience.TimeoutRetry{})
}

// TestGuardPassThrough proves the pass-through stance: a chain over an unarmed
// manager still runs the call — its executor applies no rate limit, breaker or
// retry — so the call runs inline and returns its result unchanged, with the
// guarded layer's identity passed explicitly to the executor.
func TestGuardPassThrough(t *testing.T) {
	c := NewClient(nil, Config{Hosts: []string{"127.0.0.1"}}, newTestRuntime(t))
	tail := &fakeTail{}
	cap := &captureExec{next: c.exec}
	head := NewGuardQuery(tail, cap, "cassandra:test", "SELECT 1", testProp)

	boom := errors.New("boom")
	assert.Error(t, head.Exec(context.Background())).Nil()
	assert.That(t, cap.ops).Equal([]string{"exec"})
	assert.That(t, tail.execs).Equal(1)
	tail.err = boom
	assert.Error(t, head.Exec(context.Background())).Is(boom)
}

// TestGuardRateLimit confirms the flow-control path: once the burst is spent,
// the statement is rejected without reaching the tail.
func TestGuardRateLimit(t *testing.T) {
	cap := &captureExec{next: newGuardedExec(t, ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1})}
	tail := &fakeTail{}
	head := NewGuardQuery(tail, cap, "cassandra:test", "INSERT INTO t VALUES(?)", testProp)

	assert.Error(t, head.Exec(context.Background())).Nil()
	assert.Error(t, head.Exec(context.Background())).Is(chain.ErrRateLimited)
	assert.That(t, cap.ops).Equal([]string{"exec", "exec"}) // identity reaches the executor on every call
	assert.That(t, tail.execs).Equal(1)                     // the rejected statement never ran

	// A rejected Iter must not hand back a zero-value iterator the caller could
	// scan: the rejection is an error and the iterator is nil.
	iter, err := head.Iter(context.Background())
	assert.That(t, iter).Nil()
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, cap.ops).Equal([]string{"exec", "exec", "query"})
}

// fakeRequestError implements gocql.RequestError: the driver's concrete error
// types are not externally constructible, but the interface is.
type fakeRequestError struct{ code int }

func (e fakeRequestError) Code() int       { return e.code }
func (e fakeRequestError) Message() string { return "fake" }
func (e fakeRequestError) Error() string   { return "fake" }

// TestClientQueryErrorClassification pins the protocol-spec split: client-side
// verdicts are normal; conditions of the cluster are faults.
func TestClientQueryErrorClassification(t *testing.T) {
	for _, code := range []int{
		gocql.ErrCodeProtocol, gocql.ErrCodeCredentials, gocql.ErrCodeSyntax,
		gocql.ErrCodeUnauthorized, gocql.ErrCodeInvalid, gocql.ErrCodeConfig,
		gocql.ErrCodeAlreadyExists,
	} {
		assert.That(t, isClientQueryError(fakeRequestError{code})).True()
	}
	for _, code := range []int{
		gocql.ErrCodeServer, gocql.ErrCodeUnavailable, gocql.ErrCodeOverloaded,
		gocql.ErrCodeBootstrapping, gocql.ErrCodeTruncate, gocql.ErrCodeWriteTimeout,
		gocql.ErrCodeReadTimeout, gocql.ErrCodeReadFailure, gocql.ErrCodeFunctionFailure,
		gocql.ErrCodeWriteFailure, gocql.ErrCodeCDCWriteFailure,
		gocql.ErrCodeCASWriteUnknown, gocql.ErrCodeUnprepared,
	} {
		assert.That(t, isClientQueryError(fakeRequestError{code})).False()
	}
	assert.That(t, isClientQueryError(errors.New("connection refused"))).False()
}

// TestRetryableQueryErrorClassification pins the protocol's transient codes:
// another attempt may succeed; client verdicts and transport errors may not.
func TestRetryableQueryErrorClassification(t *testing.T) {
	for _, code := range []int{
		gocql.ErrCodeUnavailable, gocql.ErrCodeOverloaded, gocql.ErrCodeBootstrapping,
		gocql.ErrCodeWriteTimeout, gocql.ErrCodeReadTimeout, gocql.ErrCodeReadFailure,
		gocql.ErrCodeWriteFailure,
	} {
		assert.That(t, isRetryableQueryError(fakeRequestError{code})).True()
	}
	for _, code := range []int{
		gocql.ErrCodeServer, gocql.ErrCodeSyntax, gocql.ErrCodeInvalid,
		gocql.ErrCodeUnprepared, gocql.ErrCodeAlreadyExists,
		// Retrying an unknown CAS outcome can report applied=false for a write
		// that landed, so it is deliberately not retryable.
		gocql.ErrCodeCASWriteUnknown,
	} {
		assert.That(t, isRetryableQueryError(fakeRequestError{code})).False()
	}
	assert.That(t, isRetryableQueryError(errors.New("connection reset"))).False()
}

// TestGuardRetriesTransient proves a transient verdict reaches the retry loop
// while the caller still receives the original error. The guard itself only
// classifies; whether a call opts into retry is decided by the Query/Batch
// wrapper above it (TestQueryRetryPolicyByTerminal, TestBatchNeverRetried).
func TestGuardRetriesTransient(t *testing.T) {
	tail := &fakeTail{err: fakeRequestError{gocql.ErrCodeUnavailable}}
	head := NewGuardQuery(tail, newRetryExec(t, 2), "cassandra:test", "SELECT 1", testProp)

	assert.Error(t, head.Exec(context.Background())).Is(fakeRequestError{gocql.ErrCodeUnavailable})
	assert.That(t, tail.execs).Equal(3)
}

// newTestQuery wires a Query the way Client.query does: the guarded layer over
// tail under a retry-enabled executor.
func newTestQuery(tail InnerQuery, exec chain.Executor, stmt string) *Query {
	return &Query{
		state: NewRawQuery(&gocql.Query{}),
		chain: NewGuardQuery(tail, exec, "cassandra:test", stmt, testProp),
	}
}

// TestQueryRetryPolicyByTerminal proves the wrapper decides retry per terminal:
// writes (Exec) and CAS are never retried unless Exec is explicitly marked
// Idempotent(true), while read terminals keep the configured retry policy.
func TestQueryRetryPolicyByTerminal(t *testing.T) {
	unavailable := fakeRequestError{gocql.ErrCodeUnavailable}
	writeTimeout := fakeRequestError{gocql.ErrCodeWriteTimeout}

	t.Run("default Exec is not retried", func(t *testing.T) {
		tail := &fakeTail{err: unavailable}
		q := newTestQuery(tail, newRetryExec(t, 2), "INSERT INTO t VALUES (1)")
		assert.Error(t, q.Exec(context.Background())).Is(unavailable)
		assert.That(t, tail.execs).Equal(1)
	})

	t.Run("transport error on default Exec is not retried", func(t *testing.T) {
		netErr := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}
		tail := &fakeTail{err: netErr}
		q := newTestQuery(tail, newRetryExec(t, 2), "INSERT INTO t VALUES (1)")
		assert.Error(t, q.Exec(context.Background())).Is(netErr)
		assert.That(t, tail.execs).Equal(1)
	})

	t.Run("Idempotent(true) Exec is retried", func(t *testing.T) {
		tail := &fakeTail{err: unavailable}
		q := newTestQuery(tail, newRetryExec(t, 2), "UPDATE t SET v = ? WHERE id = ?")
		assert.Error(t, q.Idempotent(true).Exec(context.Background())).Is(unavailable)
		assert.That(t, tail.execs).Equal(3)
	})

	t.Run("read terminals are retried without Idempotent", func(t *testing.T) {
		tail := &fakeTail{err: unavailable}
		q := newTestQuery(tail, newRetryExec(t, 2), "SELECT v FROM t")
		assert.Error(t, q.Scan(context.Background())).Is(unavailable)
		assert.That(t, tail.scanExecs).Equal(3)

		tail = &fakeTail{err: unavailable}
		q = newTestQuery(tail, newRetryExec(t, 2), "SELECT v FROM t")
		assert.Error(t, q.MapScan(context.Background(), map[string]any{})).Is(unavailable)
		assert.That(t, tail.mapScanExecs).Equal(3)

		tail = &fakeTail{err: unavailable}
		q = newTestQuery(tail, newRetryExec(t, 2), "SELECT v FROM t")
		it, err := q.Iter(context.Background())
		assert.That(t, it).Nil()
		assert.Error(t, err).Is(unavailable)
		assert.That(t, tail.iterExecs).Equal(3)
	})

	t.Run("CAS is never retried even when marked Idempotent", func(t *testing.T) {
		tail := &fakeTail{err: writeTimeout}
		q := newTestQuery(tail, newRetryExec(t, 2), "UPDATE t SET v = ? WHERE id = ? IF v = ?")
		_, err := q.Idempotent(true).ScanCAS(context.Background(), new(any))
		assert.Error(t, err).Is(writeTimeout)
		assert.That(t, tail.scanCASExecs).Equal(1)

		tail = &fakeTail{err: unavailable}
		q = newTestQuery(tail, newRetryExec(t, 2), "UPDATE t SET v = ? WHERE id = ? IF v = ?")
		_, err = q.Idempotent(true).MapScanCAS(context.Background(), map[string]any{})
		assert.Error(t, err).Is(unavailable)
		assert.That(t, tail.mapScanCASExecs).Equal(1)
	})
}

// TestNormalQueryOutcomeDoesNotTripBreaker proves the declaration reaches the
// executor: "no rows" and a client-side verdict are returned verbatim but count
// as neither a breaker failure nor a retry trigger.
func TestNormalQueryOutcomeDoesNotTripBreaker(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyBreaker(resilience.BreakerSettings{Services: []resilience.BreakerService{{
		Service: "cassandra:test",
		Rules: []resilience.BreakerRule{{
			ActionMatch:   matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			BreakerPolicy: resilience.BreakerPolicy{ErrorThreshold: 1, OpenDuration: time.Hour},
		}},
	}}})).Nil()

	for name, normal := range map[string]error{
		"not found":    gocql.ErrNotFound,
		"syntax error": fakeRequestError{gocql.ErrCodeSyntax},
	} {
		t.Run(name, func(t *testing.T) {
			tail := &fakeTail{err: normal}
			head := NewGuardQuery(tail, m.Wrap("svc", nil, resilience.TimeoutRetry{}), "cassandra:test", "SELECT 1", testProp)
			assert.Error(t, head.Exec(context.Background())).Is(normal)
			// Had it counted, this second call would be short-circuited.
			assert.Error(t, head.Exec(context.Background())).Is(normal)
		})
	}
}

// passthroughLayer wraps a chain head and delegates — the wrap-head protocol on
// the builder, which now carries no identity of its own (the guarded layer below
// builds and passes it to the executor).
type passthroughLayer struct {
	InnerQuery
}

func (p passthroughLayer) Exec(ctx context.Context) error { return p.InnerQuery.Exec(ctx) }

// TestInnerQueryReorganize pins the wrap-head protocol on the builder: a custom
// layer over the query's chain head still runs the terminal method through the
// guarded chain below it, whose identity reaches the executor.
func TestInnerQueryReorganize(t *testing.T) {
	c := NewClient(nil, Config{Hosts: []string{"127.0.0.1"}}, newTestRuntime(t))
	tail := &fakeTail{}
	cap := &captureExec{next: c.exec}
	head := NewGuardQuery(tail, cap, "cassandra:test", "SELECT original", testProp)

	wrapped := passthroughLayer{InnerQuery: head}
	assert.Error(t, wrapped.Exec(context.Background())).Nil()
	assert.That(t, cap.ops).Equal([]string{"exec"})
	assert.That(t, tail.execs).Equal(1)
}

// TestQueryWrapperApplies pins the client-level hook: the wrapper set on the
// client is applied over the default statement chain when the chain is
// assembled, so every statement the client creates carries it.
func TestQueryWrapperApplies(t *testing.T) {
	wrapped := false
	c := NewClient(nil, Config{Hosts: []string{"test"}}, newTestRuntime(t))
	c.SetQueryWrapper(func(head InnerQuery) InnerQuery {
		wrapped = true
		return passthroughLayer{InnerQuery: head}
	})
	q := c.query(&gocql.Query{}, "SELECT 1")
	_, ok := q.chain.(passthroughLayer)
	assert.That(t, ok).True()
	assert.That(t, wrapped).True()
}

// TestQueryChainingStaysGuarded pins the no-embedding rule: every configurator
// hands back the wrapper with its chain intact, so a chained call still runs
// through the guarded layer; the settings land on the driver statement the tail
// executes.
func TestQueryChainingStaysGuarded(t *testing.T) {
	c := NewClient(nil, Config{Hosts: []string{"127.0.0.1"}}, newTestRuntime(t))
	tail := &fakeTail{}
	cap := &captureExec{next: c.exec}

	st := NewRawQuery(&gocql.Query{})
	q := &Query{state: st, chain: NewGuardQuery(tail, cap, "cassandra:test", "SELECT 1", testProp)}

	// The caller's ctx reaches the tail through the chain (the chain derives a
	// round context from it), which is why no context is stored on the builder.
	ctx := context.WithValue(context.Background(), ctxKey{}, "caller")
	chained := q.Consistency(gocql.Quorum).PageSize(10).Idempotent(true).PageState([]byte("cursor"))
	assert.That(t, chained).Same(q) // same wrapper, same Chain

	assert.Error(t, chained.Exec(ctx)).Nil()
	assert.That(t, cap.ops).Equal([]string{"exec"})
	assert.That(t, tail.execs).Equal(1)
	assert.That(t, tail.ctx.Value(ctxKey{})).Equal("caller")

	// The settings landed on the driver statement the tail executes.
	assert.That(t, chained.state.raw.GetConsistency()).Equal(gocql.Quorum)
	assert.That(t, chained.state.raw.IsIdempotent()).True()
}

// fakeBatchTail is a scripted InnerBatch tail: it counts executions per
// terminal and answers from a settable error. It stands in for the raw adapter
// so chain tests need no live Cassandra cluster.
type fakeBatchTail struct {
	execs           int
	execCASExecs    int
	mapExecCASExecs int
	err             error
}

func (f *fakeBatchTail) Exec(context.Context) error {
	f.execs++
	return f.err
}

func (f *fakeBatchTail) ExecCAS(context.Context, ...any) (bool, *gocql.Iter, error) {
	f.execCASExecs++
	return false, nil, f.err
}

func (f *fakeBatchTail) MapExecCAS(context.Context, map[string]any) (bool, *gocql.Iter, error) {
	f.mapExecCASExecs++
	return false, nil, f.err
}

// TestBatchGuarded proves a batch is one governed call: the identity "batch"
// reaches the executor explicitly, a rejection never runs the batch, and the
// guarded layer delegates to the chain tail it was built over.
func TestBatchGuarded(t *testing.T) {
	cap := &captureExec{next: newGuardedExec(t, ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1})}
	tail := &fakeBatchTail{}
	head := NewGuardBatch(tail, cap, "cassandra:test", testProp)

	assert.Error(t, head.Exec(context.Background())).Nil()
	assert.Error(t, head.Exec(context.Background())).Is(chain.ErrRateLimited)
	assert.That(t, cap.ops).Equal([]string{"batch", "batch"})
	assert.That(t, tail.execs).Equal(1) // the rejected batch never ran
}

// TestBatchNeverRetried proves batches stay out of the retry loop even when
// the policy allows retries: a batch carries writes with no idempotency opt-in.
func TestBatchNeverRetried(t *testing.T) {
	unavailable := fakeRequestError{gocql.ErrCodeUnavailable}
	writeTimeout := fakeRequestError{gocql.ErrCodeWriteTimeout}

	tail := &fakeBatchTail{err: unavailable}
	b := &Batch{chain: NewGuardBatch(tail, newRetryExec(t, 2), "cassandra:test", testProp)}
	assert.Error(t, b.Exec(context.Background())).Is(unavailable)
	assert.That(t, tail.execs).Equal(1)

	tail = &fakeBatchTail{err: writeTimeout}
	b = &Batch{chain: NewGuardBatch(tail, newRetryExec(t, 2), "cassandra:test", testProp)}
	_, _, err := b.ExecCAS(context.Background(), new(any))
	assert.Error(t, err).Is(writeTimeout)
	assert.That(t, tail.execCASExecs).Equal(1)

	tail = &fakeBatchTail{err: unavailable}
	b = &Batch{chain: NewGuardBatch(tail, newRetryExec(t, 2), "cassandra:test", testProp)}
	_, _, err = b.MapExecCAS(context.Background(), map[string]any{})
	assert.Error(t, err).Is(unavailable)
	assert.That(t, tail.mapExecCASExecs).Equal(1)
}

// mustLbManager builds the load-balancing authority the test's runtime needs.
func mustLbManager(t *testing.T) *loadbalance.Manager {
	t.Helper()
	obs, err := loadbalance.NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	return loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), obs, loadbalance.ManagerConfig{})
}

// attrsLine renders attributes as "k=v" pairs in slice order.
func attrsLine(attrs []attribute.KeyValue) string {
	parts := make([]string, 0, len(attrs))
	for _, a := range attrs {
		parts = append(parts, string(a.Key)+"="+a.Value.Emit())
	}
	return strings.Join(parts, ",")
}

// execOp builds the identity a statement of stmt would carry, through the
// production path (the guarded layer's op builder).
func execOp(stmt string) chain.Operation {
	g := &GuardQuery{service: "cassandra:test", stmt: stmt, prop: testProp}
	return g.op(context.Background(), "exec")
}

// TestOperationDeclaresFamilyVocabulary proves one statement declares the
// identity the emitter needs: the operation name for the span, the family's
// metric prefix, the db.* labels and this starter's access-log tag.
func TestOperationDeclaresFamilyVocabulary(t *testing.T) {
	op := execOp("INSERT INTO t VALUES (1)")
	assert.String(t, op.Request.Action).Equal("exec")
	assert.String(t, op.Observe.Metric.Name).Equal("db.client")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("db.system=cassandra,db.operation=exec")
	assert.That(t, op.Observe.Log.Tag == accessTag).True()
}

// TestOperationStatementStaysOutOfLabels is the cardinality guard: a CQL
// statement must reach the span and the log but never a metric label, or the
// series multiply without bound. It is asserted on Attrs because Attrs is what
// labels are built from.
func TestOperationStatementStaysOutOfLabels(t *testing.T) {
	op := execOp("INSERT INTO t VALUES (1)")
	for _, a := range op.Observe.Metric.Attrs {
		assert.That(t, string(a.Key) == "db.statement").False()
	}
	assert.String(t, attrsLine(detailAttrs(op))).Equal("db.statement=INSERT INTO t VALUES (1)")
}

// TestOperationWithoutStatementCarriesNoDetail proves a statement-less
// operation carries no detail, which is also what levelled its success log at
// Info rather than Debug — the same rule the emitter applies.
func TestOperationWithoutStatementCarriesNoDetail(t *testing.T) {
	assert.Number(t, len(detailAttrs(execOp("")))).Equal(0)
}

// TestOperationTruncatesStatement proves a long statement is bounded before it
// reaches the span or the log.
func TestOperationTruncatesStatement(t *testing.T) {
	op := execOp(strings.Repeat("x", 512+50))
	assert.Number(t, len(detailAttrs(op)[0].Value.AsString())).Equal(512)
}

// TestBatchOperationDeclaresItsIdentity pins the batch identity: op "batch"
// with no statement detail (no single text identifies a multi-statement batch).
func TestBatchOperationDeclaresItsIdentity(t *testing.T) {
	g := &GuardBatch{service: "cassandra:test", prop: testProp}
	op := g.op(context.Background())
	assert.String(t, op.Request.Action).Equal("batch")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("db.system=cassandra,db.operation=batch")
	assert.Number(t, len(detailAttrs(op))).Equal(0)
	assert.That(t, op.Observe.Log.Tag == accessTag).True()
}

// detailAttrs returns the operation's span attributes that are NOT metric
// labels — the per-call detail the old Call.Detail field held, reconstructed
// from the split destination lists.
func detailAttrs(op chain.Operation) []attribute.KeyValue {
	labeled := make(map[attribute.Key]bool, len(op.Observe.Metric.Attrs))
	for _, a := range op.Observe.Metric.Attrs {
		labeled[a.Key] = true
	}
	var out []attribute.KeyValue
	for _, a := range op.Observe.Span.Attrs {
		if !labeled[a.Key] {
			out = append(out, a)
		}
	}
	return out
}
