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

package resilience

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	govresilience "go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/testing/assert"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

func newExec(t *testing.T, p any) chain.Executor {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := govresilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	switch v := p.(type) {
	case nil:
	case govresilience.TimeoutRetry:
		assert.Error(t, m.ApplyTimeoutRetry(govresilience.TimeoutRetrySettings{Services: []govresilience.TimeoutRetryService{{
			Service: "svc",
			Rules: []govresilience.TimeoutRetryRule{{
				ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				TimeoutRetry: v,
			}},
		}}})).Nil()
	case govresilience.BreakerPolicy:
		assert.Error(t, m.ApplyBreaker(govresilience.BreakerSettings{Services: []govresilience.BreakerService{{
			Service: "svc",
			Rules: []govresilience.BreakerRule{{
				ActionMatch:   matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				BreakerPolicy: v,
			}},
		}}})).Nil()
	case ratelimit.Policy:
		assert.Error(t, m.ApplyRateLimit(govresilience.RateLimitSettings{Services: []govresilience.RateLimitService{{
			Service: "svc",
			Rules: []govresilience.RateLimitRule{{
				ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				Policy:      v,
			}},
		}}})).Nil()
	}
	return m.Wrap("svc", nil, govresilience.TimeoutRetry{})
}

// TestRunGuardRecordNotFoundNeverTripsBreaker is the gorm-specific nuance:
// gorm.ErrRecordNotFound is a normal outcome, not a failure, so no amount of
// misses may open the circuit.
func TestRunGuardRecordNotFoundNeverTripsBreaker(t *testing.T) {
	exec := newExec(t, govresilience.BreakerPolicy{ErrorThreshold: 2})
	defer func() { _ = exec.Close() }()

	for range 10 {
		err := runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, func(context.Context) error {
			return gorm.ErrRecordNotFound
		})
		assert.Error(t, err).Is(gorm.ErrRecordNotFound)
	}
	// A subsequent real op still runs (breaker never opened).
	err := runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, func(context.Context) error { return nil })
	assert.Error(t, err).Nil()
}

// fakeTranslator stands in for a dialect's ErrorTranslator: it maps one driver
// error to gorm's constraint sentinel, exactly as mysql/postgres/sqlite do.
type fakeTranslator struct {
	driverErr error
	verdict   error
}

func (f fakeTranslator) Translate(err error) error {
	if errors.Is(err, f.driverErr) {
		return f.verdict
	}
	return err
}

// TestRunGuardConstraintVerdictNeverTripsBreaker proves a constraint rejection
// is classified through the DIALECT's translator and counts as a normal
// outcome — while the caller still receives the driver's own error.
func TestRunGuardConstraintNeverTripsBreaker(t *testing.T) {
	dupKey := errors.New("Error 1062: Duplicate entry")
	exec := newExec(t, govresilience.BreakerPolicy{ErrorThreshold: 1, OpenDuration: time.Hour})
	defer func() { _ = exec.Close() }()
	translator := fakeTranslator{driverErr: dupKey, verdict: gorm.ErrDuplicatedKey}

	calls := 0
	call := func() error {
		calls++
		return runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, translator, func(context.Context) error {
			return dupKey
		})
	}
	// The driver error is returned verbatim, not the sentinel.
	assert.Error(t, call()).Is(dupKey)
	assert.Error(t, call()).Is(dupKey)
	assert.Number(t, calls).Equal(2)
}

// TestRunGuardLocalVerdictNeverTripsBreaker proves gorm's own refusals — a
// statement gorm never sent — are no evidence against the database, while the
// caller still receives the error.
func TestRunGuardLocalVerdictNeverTripsBreaker(t *testing.T) {
	exec := newExec(t, govresilience.BreakerPolicy{ErrorThreshold: 1, OpenDuration: time.Hour})
	defer func() { _ = exec.Close() }()

	call := func() error {
		return runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil,
			func(context.Context) error { return gorm.ErrMissingWhereClause })
	}
	for range 5 {
		err := call()
		assert.Error(t, err).Is(gorm.ErrMissingWhereClause)
		assert.That(t, chain.IsAnswerError(err)).True("the verdict is marked for the health layers")
	}
	// The breaker never opened.
	assert.Error(t, runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil,
		func(context.Context) error { return nil })).Nil()
}

func TestIsLocalVerdict(t *testing.T) {
	for _, sentinel := range localSentinels {
		assert.That(t, isLocalVerdict(sentinel)).True()
	}
	assert.That(t, isLocalVerdict(errors.New("connection reset"))).False()
	// Record-not-found is a normal RESULT, not a local refusal: it belongs to
	// AsSuccess, and must not be swallowed into this predicate.
	assert.That(t, isLocalVerdict(gorm.ErrRecordNotFound)).False()
}

func TestIsConstraintVerdict(t *testing.T) {
	driverErr := errors.New("constraint")
	for _, verdict := range []error{
		gorm.ErrDuplicatedKey, gorm.ErrForeignKeyViolated, gorm.ErrCheckConstraintViolated,
	} {
		tr := fakeTranslator{driverErr: driverErr, verdict: verdict}
		assert.That(t, isConstraintVerdict(tr, driverErr)).True()
	}
	other := errors.New("connection reset")
	assert.That(t, isConstraintVerdict(fakeTranslator{driverErr: driverErr, verdict: gorm.ErrDuplicatedKey}, other)).False()
}

// TestRunGuardRealErrorsTripBreaker confirms genuine failures open the circuit
// and the rejection is surfaced to the caller.
func TestRunGuardRealErrorsTripBreaker(t *testing.T) {
	exec := newExec(t, govresilience.BreakerPolicy{ErrorThreshold: 2})
	defer func() { _ = exec.Close() }()

	boom := errors.New("connection reset")
	assert.Error(t, runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, func(context.Context) error { return boom })).Is(boom)
	assert.Error(t, runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, func(context.Context) error { return boom })).Is(boom)
	// Breaker now open: the next call is short-circuited before the stub runs.
	assert.Error(t, runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, func(context.Context) error { return nil })).Is(chain.ErrCircuitOpen)
}

// TestRunGuardRateLimitRejects confirms the flow-control path. Following
// Guava, the stockpile starts empty and a charge never waits for its own cost:
// the first operation is granted at the head of the pipeline and owes one pace
// of wait, so the next one is refused (MaxWait 0 admits only a free pipeline)
// without invoking the stub.
func TestRunGuardRateLimitRejects(t *testing.T) {
	exec := newExec(t, ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 2})
	defer func() { _ = exec.Close() }()

	var ran int
	stub := func(context.Context) error { ran++; return nil }
	assert.Error(t, runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, stub)).Nil()
	err := runGuard(context.Background(), exec, chain.Operation{Service: "svc"}, nil, stub)
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, ran).Equal(1) // the rejected call never reached the stub
}

// retryableErr is a transient failure in the chain's vocabulary: ShouldRetry
// asks the error itself, so the fake pool's failure must answer "yes".
type retryableErr struct{ error }

func (retryableErr) Retryable() bool { return true }

// failingPool is a gorm.ConnPool whose every statement fails transiently and
// is counted, so a test can tell one attempt from a retried one.
type failingPool struct{ calls int }

func (p *failingPool) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, retryableErr{errors.New("prepare reset")}
}
func (p *failingPool) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	p.calls++
	return nil, retryableErr{errors.New("exec reset")}
}
func (p *failingPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	p.calls++
	return nil, retryableErr{errors.New("query reset")}
}
func (p *failingPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row {
	p.calls++
	return nil
}

// failingDialector hands gorm the failingPool and the default callbacks a real
// dialect would register (gorm itself registers none — that is the dialector's
// job); the tests only ever run Raw, so the migrator/quote/explain halves are
// never consulted.
type failingDialector struct{ pool gorm.ConnPool }

func (d failingDialector) Name() string { return "failing" }
func (d failingDialector) Initialize(db *gorm.DB) error {
	db.ConnPool = d.pool
	callbacks.RegisterDefaultCallbacks(db, &callbacks.Config{})
	return nil
}
func (d failingDialector) Migrator(*gorm.DB) gorm.Migrator                     { return nil }
func (failingDialector) BindVarTo(clause.Writer, *gorm.Statement, interface{}) {}
func (failingDialector) QuoteTo(clause.Writer, string)                         {}
func (failingDialector) Explain(string, ...interface{}) string                 { return "" }
func (failingDialector) DataTypeOf(*schema.Field) string                       { return "" }
func (failingDialector) DefaultValueOf(*schema.Field) clause.Expression {
	return nil
}

// newFailingDB opens gorm over the counting failing pool with the resilience
// wrapper installed and a two-attempt retry policy, so a plain call runs twice.
func newFailingDB(t *testing.T, opts ...Option) (*gorm.DB, *failingPool) {
	t.Helper()
	pool := &failingPool{}
	db, err := gorm.Open(failingDialector{pool}, &gorm.Config{DryRun: false, DisableAutomaticPing: true})
	assert.Error(t, err).Nil("gorm open")
	exec := newExec(t, govresilience.TimeoutRetry{Retry: govresilience.Retry{MaxRetries: 2}})
	t.Cleanup(func() { _ = exec.Close() })
	opFor := func(*gorm.DB, string) chain.Operation { return chain.Operation{Service: "svc"} }
	assert.Error(t, ApplyCallbacks(db, exec, "svc", opFor, opts...)).Nil("apply callbacks")
	return db, pool
}

// TestApplyCallbacksRetriesByPolicy is the baseline NoRetryWhen is measured
// against: under a retry policy a transient failure is re-run, so the pool
// sees more than one attempt.
func TestApplyCallbacksRetriesByPolicy(t *testing.T) {
	db, pool := newFailingDB(t, RetryWrites(true))
	assert.Error(t, db.Exec("UPDATE t SET a = 1").Error).NotNil()
	assert.That(t, pool.calls).Equal(3) // 1 + MaxRetries
}

// TestApplyCallbacksNoRetryWhenRunsOnce proves the per-DB guard: when the
// predicate answers true for the call's context, the wrapper marks it
// NoRetry, so the same transient failure runs exactly once — the side effect
// (a branch registered with a coordinator, a message published) is never
// repeated by a retry the label's policy would otherwise allow.
func TestApplyCallbacksNoRetryWhenRunsOnce(t *testing.T) {
	db, pool := newFailingDB(t, NoRetryWhen(func(context.Context) bool { return true }), RetryWrites(true))
	assert.Error(t, db.Exec("UPDATE t SET a = 1").Error).NotNil()
	assert.That(t, pool.calls).Equal(1)
}

// TestApplyCallbacksNoRetryWhenIsPerCall proves the predicate is asked per
// call: a false answer leaves the policy in charge, so the retry still runs.
func TestApplyCallbacksNoRetryWhenIsPerCall(t *testing.T) {
	db, pool := newFailingDB(t, NoRetryWhen(func(context.Context) bool { return false }), RetryWrites(true))
	assert.Error(t, db.Exec("UPDATE t SET a = 1").Error).NotNil()
	assert.That(t, pool.calls).Equal(3)
}

// TestApplyCallbacksWritesNoRetryByDefault proves the unified write guard: a
// write statement runs once however the retry policy is configured, unless
// the instance opted in with retry-writes.
func TestApplyCallbacksWritesNoRetryByDefault(t *testing.T) {
	db, pool := newFailingDB(t)
	assert.Error(t, db.Exec("UPDATE t SET a = 1").Error).NotNil()
	assert.That(t, pool.calls).Equal(1)
}

// TestApplyCallbacksRowContextSurvivesReturn proves gorm:row passes a context
// whose cancellation follows the caller's context rather than the attempt's
// per-round timeout: QueryRowContext returns an unconsumed *sql.Row, so a
// context cancelled on callback return would asynchronously close it before
// Scan runs.
func TestApplyCallbacksRowContextSurvivesReturn(t *testing.T) {
	var seenCtx context.Context
	pool := &rowCapturePool{onQueryRow: func(ctx context.Context) { seenCtx = ctx }}
	db, err := gorm.Open(failingDialector{pool}, &gorm.Config{DryRun: false, DisableAutomaticPing: true})
	assert.Error(t, err).Nil("gorm open")
	exec := newExec(t, govresilience.TimeoutRetry{Timeout: time.Second})
	t.Cleanup(func() { _ = exec.Close() })
	opFor := func(*gorm.DB, string) chain.Operation { return chain.Operation{Service: "svc"} }
	assert.Error(t, ApplyCallbacks(db, exec, "svc", opFor)).Nil("apply callbacks")

	callerCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = db.WithContext(callerCtx).Raw("SELECT 1").Row()

	assert.That(t, seenCtx != nil).True()
	assert.Error(t, seenCtx.Err()).Nil("row context must still be live for Scan after callback returns")
	cancel()
	assert.Error(t, seenCtx.Err()).Is(context.Canceled)
}

type rowCapturePool struct {
	failingPool
	onQueryRow func(context.Context)
}

func (p *rowCapturePool) QueryRowContext(ctx context.Context, _ string, _ ...any) *sql.Row {
	if p.onQueryRow != nil {
		p.onQueryRow(ctx)
	}
	return nil
}

// failingTxPool looks like a transaction connection to gorm (it implements
// gorm.TxCommitter), which is exactly how the callbacks detect "this statement
// runs inside a transaction".
type failingTxPool struct{ failingPool }

func (p *failingTxPool) Commit() error   { return nil }
func (p *failingTxPool) Rollback() error { return nil }

// countingExec counts Executes and delegates straight to the round function.
type countingExec struct{ n int }

func (c *countingExec) Execute(ctx context.Context, op chain.Operation, rec *chain.Recorder, fn chain.RoundFunc) error {
	c.n++
	return fn(ctx, rec.NewRound())
}
func (c *countingExec) Close() error { return nil }

// TestApplyCallbacksTransactionUsesTxExecutorAndNeverRetries pins the
// transaction semantics: a statement inside a transaction runs on the executor
// WITHOUT endpoint addressing (a transaction is bound to the connection its
// Begin picked) and is never retried, even under a retry policy.
func TestApplyCallbacksTransactionUsesTxExecutorAndNeverRetries(t *testing.T) {
	pool := &failingTxPool{}
	db, err := gorm.Open(failingDialector{pool}, &gorm.Config{DryRun: false, DisableAutomaticPing: true})
	assert.Error(t, err).Nil("gorm open")

	mainExec := &countingExec{}
	txExec := &countingExec{}
	opFor := func(*gorm.DB, string) chain.Operation { return chain.Operation{Service: "svc"} }
	assert.Error(t, ApplyCallbacks(db, mainExec, "svc", opFor, WithTransactionExecutor(txExec))).Nil("apply callbacks")

	// A retry policy on the tx executor must not be reached twice: in-tx calls
	// are marked NoRetry.
	assert.Error(t, db.Exec("UPDATE t SET a = 1").Error).NotNil()
	assert.That(t, pool.calls).Equal(1)
	assert.That(t, mainExec.n).Equal(0)
	assert.That(t, txExec.n).Equal(1)
}
