package StarterNeo4j

import (
	"context"
	"errors"
	"testing"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/testing/assert"
)

// --- fakes: the slices of the driver's interfaces the wrappers call ---

// fakeSession counts the calls the session wrapper places and answers from a
// settable error. It hands the managed-transaction callback a nil driver
// transaction, so a test's work must not call Run on it.
type fakeSession struct {
	runs, begins, executes int
	err                    error
	lastParams             map[string]any
	lastWork               TransactionWork
}

func (f *fakeSession) LastBookmarks() neo4j.Bookmarks { return nil }

func (f *fakeSession) BeginTransaction(context.Context, ...func(*neo4j.TransactionConfig)) (neo4j.ExplicitTransaction, error) {
	f.begins++
	return nil, f.err
}

func (f *fakeSession) ExecuteRead(ctx context.Context, work neo4j.ManagedTransactionWork, _ ...func(*neo4j.TransactionConfig)) (any, error) {
	return f.execute(ctx, work)
}

func (f *fakeSession) ExecuteWrite(ctx context.Context, work neo4j.ManagedTransactionWork, _ ...func(*neo4j.TransactionConfig)) (any, error) {
	return f.execute(ctx, work)
}

func (f *fakeSession) execute(ctx context.Context, work neo4j.ManagedTransactionWork) (any, error) {
	f.executes++
	return work(nil)
}

func (f *fakeSession) Run(_ context.Context, _ string, params map[string]any, _ ...func(*neo4j.TransactionConfig)) (neo4j.ResultWithContext, error) {
	f.runs++
	f.lastParams = params
	return nil, f.err
}

func (f *fakeSession) Close(context.Context) error { return nil }

// fakeTx is an explicit transaction that counts its messages.
type fakeTx struct {
	runs, commits int
	err           error
}

func (f *fakeTx) Run(context.Context, string, map[string]any) (neo4j.ResultWithContext, error) {
	f.runs++
	return nil, f.err
}
func (f *fakeTx) Commit(context.Context) error   { f.commits++; return f.err }
func (f *fakeTx) Rollback(context.Context) error { return f.err }
func (f *fakeTx) Close(context.Context) error    { return f.err }

// fakeResult is a scripted cursor: Next hands out the given number of records
// in order, then ends and reports the settable error on every further fetch.
type fakeResult struct {
	records int // how many records are still to hand out
	err     error
	nexts   int
	ended   bool // a fetch past the last record has been made
}

func (f *fakeResult) Keys() ([]string, error) { return []string{"n"}, nil }
func (f *fakeResult) NextRecord(ctx context.Context, record **neo4j.Record) bool {
	if !f.Next(ctx) {
		return false
	}
	*record = f.Record()
	return true
}
func (f *fakeResult) Next(context.Context) bool {
	f.nexts++
	if f.records == 0 {
		f.ended = true
		return false
	}
	f.records--
	return true
}
func (f *fakeResult) PeekRecord(ctx context.Context, record **neo4j.Record) bool { return false }
func (f *fakeResult) Peek(context.Context) bool                                  { return false }
func (f *fakeResult) Err() error {
	if !f.ended {
		return nil // still handing out records: the cursor is healthy
	}
	return f.err
}
func (f *fakeResult) Record() *neo4j.Record { return &neo4j.Record{} }
func (f *fakeResult) Collect(ctx context.Context) ([]*neo4j.Record, error) {
	var out []*neo4j.Record
	for f.Next(ctx) {
		out = append(out, f.Record())
	}
	return out, f.Err()
}
func (f *fakeResult) Single(context.Context) (*neo4j.Record, error) { return nil, f.err }
func (f *fakeResult) Consume(context.Context) (neo4j.ResultSummary, error) {
	return nil, f.err
}
func (f *fakeResult) IsOpen() bool { return f.records > 0 }

// --- executors ---

// captureExec records the db.operation each call carries and delegates.
type captureExec struct {
	next chain.Executor
	ops  []string
}

func (c *captureExec) Execute(ctx context.Context, op chain.Operation, rec *chain.Recorder, fn chain.RoundFunc) error {
	name := ""
	for _, kv := range op.Observe.Metric.Attrs {
		if string(kv.Key) == "db.operation" {
			name = kv.Value.AsString()
		}
	}
	c.ops = append(c.ops, name)
	return c.next.Execute(ctx, op, rec, fn)
}
func (c *captureExec) Close() error { return c.next.Close() }

func newManager(t *testing.T) *resilience.Manager {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	assert.Error(t, err).Nil()
	m, err := resilience.NewManager(fact)
	assert.Error(t, err).Nil()
	return m
}

// limitedClient builds a client whose executor admits one call, then rate
// limits — so a rejected call is one that never reached the fake.
func limitedClient(t *testing.T) *Client {
	m := newManager(t)
	assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "svc",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy:      ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1},
		}},
	}}})).Nil()
	return &Client{exec: m.Wrap("svc", nil, resilience.TimeoutRetry{}), serviceLabel: "svc", prop: testProp}
}

// retryingClient builds a client whose executor re-runs a transient failure
// up to twice.
func retryingClient(t *testing.T) *Client {
	m := newManager(t)
	assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "svc",
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 2}},
		}},
	}}})).Nil()
	return &Client{exec: m.Wrap("svc", nil, resilience.TimeoutRetry{}), serviceLabel: "svc", prop: testProp}
}

var (
	transientErr = &neo4j.Neo4jError{Code: "Neo.TransientError.General.DatabaseUnavailable", Msg: "unavailable"}
	clientErr    = &neo4j.Neo4jError{Code: "Neo.ClientError.Statement.SyntaxError", Msg: "invalid syntax"}
)

// --- run ---

// TestRunInline proves the no-executor stance: a hand-built Client runs the
// call as is.
func TestRunInline(t *testing.T) {
	c := &Client{}
	raw := &fakeSession{}
	s := &Session{raw: raw, c: c}
	_, err := s.Run(context.Background(), "RETURN 1", nil)
	assert.Error(t, err).Nil()
	assert.Number(t, raw.runs).Equal(1)
}

// TestRunPassThrough proves the zero-config stance: an executor over an
// unarmed manager applies nothing, and the call's identity reaches it
// explicitly with the client's service label.
func TestRunPassThrough(t *testing.T) {
	c := &Client{exec: newManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), serviceLabel: "svc", prop: testProp}
	cap := &captureExec{next: c.exec}
	c.exec = cap
	raw := &fakeSession{}
	s := &Session{raw: raw, c: c}

	_, err := s.Run(context.Background(), "RETURN 1", map[string]any{"k": "v"})
	assert.Error(t, err).Nil()
	assert.Slice(t, cap.ops).Equal([]string{"run"})
	assert.That(t, raw.lastParams).Equal(map[string]any{"k": "v"}) // the parameters reach the driver untouched
}

// TestRunRateLimit confirms the flow-control path: once the burst is spent,
// the statement is rejected without reaching the driver.
func TestRunRateLimit(t *testing.T) {
	c := limitedClient(t)
	cap := &captureExec{next: c.exec}
	c.exec = cap
	raw := &fakeSession{}
	s := &Session{raw: raw, c: c}

	_, err := s.Run(context.Background(), "RETURN 1", nil)
	assert.Error(t, err).Nil()
	_, err = s.Run(context.Background(), "RETURN 1", nil)
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.Slice(t, cap.ops).Equal([]string{"run", "run"})
	assert.Number(t, raw.runs).Equal(1) // the rejected statement never ran
}

// TestAutoCommitRetriesTransient proves an auto-commit statement follows the
// configured retry policy: the driver's transient verdict re-runs the whole
// call and the caller still receives the original error.
func TestAutoCommitRetriesTransient(t *testing.T) {
	c := retryingClient(t)
	raw := &fakeSession{err: transientErr}
	s := &Session{raw: raw, c: c}

	_, err := s.Run(context.Background(), "RETURN 1", nil)
	assert.Error(t, err).Is(transientErr)
	assert.Number(t, raw.runs).Equal(3)
}

// TestClientErrorIsNormalOutcome pins the classification: a Neo4j ClientError is
// the server's definite answer about the request, not evidence it is unhealthy
// — so it neither re-runs nor counts against the breaker.
func TestClientErrorIsNormalOutcome(t *testing.T) {
	assert.That(t, isClientError(clientErr)).True()
	assert.That(t, isClientError(transientErr)).False()
	assert.That(t, isClientError(errors.New("connection refused"))).False()

	c := retryingClient(t)
	raw := &fakeSession{err: clientErr}
	s := &Session{raw: raw, c: c}
	_, err := s.Run(context.Background(), "RETURN 1", nil)
	assert.Error(t, err).Is(clientErr)
	assert.Number(t, raw.runs).Equal(1)
}

// TestManagedTransactionNotRetried proves the driver-owns-retry guard: a
// managed transaction (which the driver re-runs itself) is never re-run by the
// governance layer, and its callback receives the governed Transaction handle.
func TestManagedTransactionNotRetried(t *testing.T) {
	c := retryingClient(t)
	cap := &captureExec{next: c.exec}
	c.exec = cap
	raw := &fakeSession{err: transientErr}
	s := &Session{raw: raw, c: c}

	var got any
	work := func(tx *Transaction) (any, error) { got = tx; return nil, raw.err }
	_, err := s.ExecuteWrite(context.Background(), work)
	assert.Error(t, err).Is(transientErr)
	assert.Number(t, raw.executes).Equal(1)
	_, isTx := got.(*Transaction)
	assert.That(t, isTx).True()

	_, err = s.ExecuteRead(context.Background(), work)
	assert.Error(t, err).Is(transientErr)
	assert.Slice(t, cap.ops).Equal([]string{"executeWrite", "executeRead"})
}

// TestExplicitTransactionMessages proves the explicit-transaction seam: BEGIN,
// RUN and COMMIT are governed calls the governance layer never re-runs, and
// Rollback/Close are plain forwards that no breaker can reject.
func TestExplicitTransactionMessages(t *testing.T) {
	c := retryingClient(t)
	cap := &captureExec{next: c.exec}
	c.exec = cap
	raw := &fakeTx{err: transientErr}
	tx := &ExplicitTransaction{raw: raw, c: c}

	_, _ = tx.Run(context.Background(), "CREATE (n)", nil)
	assert.Error(t, tx.Commit(context.Background())).Is(transientErr)
	_ = tx.Rollback(context.Background())
	_ = tx.Close(context.Background())
	assert.Number(t, raw.runs).Equal(1)
	assert.Number(t, raw.commits).Equal(1)
	assert.Slice(t, cap.ops).Equal([]string{"run", "commit"})

	raw.err = nil
	s := &Session{raw: &fakeSession{}, c: c}
	if _, err := s.BeginTransaction(context.Background()); err != nil {
		t.Fatal(err)
	}
	assert.Slice(t, cap.ops).Equal([]string{"run", "commit", "begin"})
}

// TestExplicitTransactionRejected proves a BEGIN rejected by the breaker or
// limiter never reaches the driver and surfaces as the rejection, not as a
// transaction.
func TestExplicitTransactionRejected(t *testing.T) {
	c := limitedClient(t)
	raw := &fakeSession{}
	s := &Session{raw: raw, c: c}
	c.exec = &captureExec{next: c.exec}
	_, _ = s.Run(context.Background(), "RETURN 1", nil) // spend the burst
	tx, err := s.BeginTransaction(context.Background())
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, tx == nil).True()
	assert.Number(t, raw.begins).Equal(0)
}

// TestResultFetchesGuarded proves the result cursor is governed fetch by
// fetch: every Next is a "pull" carrying the statement's text, and the retry
// owner is inherited from the statement that opened it.
func TestResultFetchesGuarded(t *testing.T) {
	c := retryingClient(t)
	cap := &captureExec{next: c.exec}
	c.exec = cap

	auto := &Result{raw: &fakeResult{records: 2, err: transientErr}, c: c, cypher: "RETURN 1", k: autoCommit}
	assert.That(t, auto.Next(context.Background())).True()
	assert.That(t, auto.Next(context.Background())).True()
	assert.That(t, auto.Next(context.Background())).False() // spent: the pull reports the error
	assert.Error(t, auto.Err()).Is(transientErr)
	assert.Number(t, auto.raw.(*fakeResult).nexts).Equal(2 + 3) // two records, then one failed pull re-run twice

	inTx := &Result{raw: &fakeResult{records: 1, err: transientErr}, c: c, cypher: "RETURN 1", k: inTransaction}
	assert.That(t, inTx.Next(context.Background())).True()
	assert.That(t, inTx.Next(context.Background())).False()
	assert.Number(t, inTx.raw.(*fakeResult).nexts).Equal(1 + 1) // the failed pull is not re-run

	var yields int // Records over a spent cursor yields the error alone, as the driver does
	for rec, err := range auto.Records(context.Background()) {
		assert.That(t, rec == nil).True()
		assert.Error(t, err).Is(transientErr)
		yields++
	}
	assert.Number(t, yields).Equal(1)
	// Each governed call is ONE Execute however many rounds it takes: the
	// failed auto-commit pull re-ran twice inside its call, the in-tx pull
	// did not re-run at all.
	assert.Slice(t, cap.ops).Equal([]string{
		"pull", "pull", "pull", // auto: 2 records + one call that re-ran the failed pull twice
		"pull", "pull", // in-tx: 1 record + the failed pull, not re-run
		"pull", // Records: one call over the spent cursor
	})
}

// TestVerifyConnectivityGuarded proves the one governed driver-level call.
func TestVerifyConnectivityGuarded(t *testing.T) {
	c := &Client{exec: newManager(t).Wrap("svc", nil, resilience.TimeoutRetry{}), serviceLabel: "svc", prop: testProp}
	cap := &captureExec{next: c.exec}
	c.exec = cap
	raw := &fakeDriver{}
	c.raw = raw
	assert.Error(t, c.VerifyConnectivity(context.Background())).Nil()
	assert.Number(t, raw.verify).Equal(1)
	assert.Slice(t, cap.ops).Equal([]string{"verifyConnectivity"})
	assert.Error(t, HealthCheck(context.Background(), c)).Nil() // the probe goes raw: no op recorded
	assert.Slice(t, cap.ops).Equal([]string{"verifyConnectivity"})
	assert.Number(t, raw.verify).Equal(2)
}

// fakeDriver answers the driver-level calls without a server.
type fakeDriver struct {
	neo4j.DriverWithContext
	verify int
}

func (f *fakeDriver) VerifyConnectivity(context.Context) error { f.verify++; return nil }
