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

// Package resilience is the shared gorm resilience adapter. It replaces
// gorm's standard create/query/update/delete/row/raw callback processors with
// wrappers that run each operation under one [chain.Executor], so every
// gorm dialect starter (mysql, postgres, clickhouse, sqlite, sqlserver) shares
// one implementation instead of copy-pasting the ~100-line callback chain each.
//
// It is the gorm seam of resilience: the same backend-neutral chain.Executor that
// other adapters drive through a redis.Hook, an http.RoundTripper or a grpc
// interceptor is here driven through gorm's callback chain. The executor is
// built per-instance by the starter (which knows its Config + driver + the
// optional observe-resilience wrapper); this package only attaches it.
//
// gorm.ErrRecordNotFound is treated as success — "no rows" is a normal outcome,
// not a fault, so it must not trip the breaker (the DB analog of redis.Nil).
package resilience

import (
	"context"
	"errors"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	govresilience "go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

// callbackProcessor is the shape of every gorm callback stage (Create/Query/...
// /Raw): it looks up a registered callback by name and replaces it.
type callbackProcessor interface {
	Get(string) func(*gorm.DB)
	Replace(string, func(*gorm.DB)) error
}

// Option configures the wrappers [ApplyCallbacks] installs.
type Option func(*callbackConfig)

type callbackConfig struct {
	noRetryWhen func(context.Context) bool
	retryWrites bool
	txExec      chain.Executor
}

// WithTransactionExecutor supplies the executor statements inside a transaction
// run on. It must be the same protection stack WITHOUT endpoint addressing: a
// transaction is bound to the connection its Begin picked, so re-picking a peer
// per statement would settle health on peers the statement never touched. The
// callbacks also mark in-tx statements [govresilience.NoRetry] regardless.
func WithTransactionExecutor(exec chain.Executor) Option {
	return func(c *callbackConfig) { c.txExec = exec }
}

// RetryWrites lifts the no-retry guard on write statements (create, update,
// delete, raw). Off by default: a governance retry re-runs the statement, so a
// write whose reply was lost could execute twice. Turn it on only for writes
// made idempotent by the caller.
func RetryWrites(allowed bool) Option {
	return func(c *callbackConfig) { c.retryWrites = allowed }
}

// NoRetryWhen is the per-DB retry guard: a predicate asked with each call's
// statement context, and a true answer marks that call [govresilience.NoRetry] so
// it runs exactly once however the label's retry policy would classify its
// failure. It is for a DB whose statements carry a side effect outside the
// statement itself that a repeat would duplicate — a Seata AT branch registered
// with the coordinator on commit — where the caller cannot be trusted to
// remember the mark on every call. The label's policy stays the single source
// of retry; this only narrows it, never widens.
func NoRetryWhen(pred func(context.Context) bool) Option {
	return func(c *callbackConfig) { c.noRetryWhen = pred }
}

// ApplyCallbacks replaces gorm's six standard processors with wrappers that run
// each operation under exec, scoped to service. A [gorm.ErrRecordNotFound] from
// the op is treated as success; resilience rejections (ErrRateLimited /
// ErrCircuitOpen / ErrBulkheadFull) surface on tx.Error so the caller sees them.
// It is a no-op for any processor gorm has not registered (Get returns nil).
//
// opFor supplies the [chain.Operation] the wrapped processor is about to run —
// its identity, built where the operation's kind and its dialect are known (see
// the observe plugin's Plugin.Operation). It is asked once per call, at the
// wrap point, and the result is passed EXPLICITLY to the executor rather than
// carried on the context. It is REQUIRED: every call declares an identity, so a
// nil builder is a wiring error rather than a "no signals" shorthand.
func ApplyCallbacks(db *gorm.DB, exec chain.Executor, service string, opFor func(*gorm.DB, string) chain.Operation, opts ...Option) error {
	if opFor == nil {
		return errutil.Explain(nil, "gorm resilience: an operation builder is required")
	}
	var cfg callbackConfig
	for _, o := range opts {
		o(&cfg)
	}
	// The dialect's own error translator answers "is this a constraint verdict"
	// without gorm's global TranslateError: we call Translate for CLASSIFICATION
	// only, so the error returned to the caller stays the driver's own. A custom
	// dialect that does not implement it classifies nothing and every error
	// remains a downstream fault.
	translator, _ := db.Dialector.(gorm.ErrorTranslator)
	steps := []struct {
		p    callbackProcessor
		name string
		kind string
	}{
		{db.Callback().Create(), "gorm:create", "create"},
		{db.Callback().Query(), "gorm:query", "query"},
		{db.Callback().Update(), "gorm:update", "update"},
		{db.Callback().Delete(), "gorm:delete", "delete"},
		{db.Callback().Row(), "gorm:row", "row"},
		{db.Callback().Raw(), "gorm:raw", "raw"},
	}
	for _, s := range steps {
		orig := s.p.Get(s.name)
		if orig == nil {
			continue
		}
		fn := orig
		kind := s.kind
		wrapped := func(tx *gorm.DB) {
			// Build the call's identity where the processor (and so its kind and
			// dialect) is known, then pass it explicitly to the executor.
			op := opFor(tx, kind)
			// The service is this executor's label; the operation states it so a
			// layer outside the executor (the fault layer) can match on it too.
			op.Service = service
			// A write is not idempotent: a governance retry re-runs the statement,
			// so it runs once unless the instance set retry-writes.
			if !cfg.retryWrites && (kind == "create" || kind == "update" || kind == "delete" || kind == "raw") {
				op.NoRetry = true
			}
			origCtx := tx.Statement.Context
			defer func() { tx.Statement.Context = origCtx }()
			// A transaction is bound to the connection its Begin picked. Its
			// statements run on that connection, so they must not be addressed (a
			// pick would settle a peer the statement never touched) and must not be
			// retried (a failed statement usually leaves the transaction unusable).
			_, inTx := tx.Statement.ConnPool.(gorm.TxCommitter)
			callExec := exec
			if inTx && cfg.txExec != nil {
				callExec = cfg.txExec
			}
			ctx := origCtx
			if inTx {
				ctx = govresilience.NoRetry(ctx)
			}
			if cfg.noRetryWhen != nil && cfg.noRetryWhen(ctx) {
				ctx = govresilience.NoRetry(ctx)
			}
			attempt := 0
			err := runGuard(ctx, callExec, op, translator, func(actx context.Context) error {
				// Stage the attempt's context on the statement: the router reads the
				// round's picked peer from it and executes on that peer's pool.
				//
				// For gorm:row (db.Row / db.Rows / db.Raw().Scan), RowQuery returns
				// an UNCONSUMED *sql.Row / *sql.Rows whose lifecycle continues AFTER
				// runGuard returns and cancels actx's per-attempt timeout. Likewise,
				// inside a transaction, drivers such as clickhouse-go bind
				// PrepareContext's ctx to a batch that is only flushed on tx.Commit().
				// Cancelling actx on callback return makes database/sql close the
				// rows or connection asynchronously before Scan/Commit runs. Keep
				// actx's values (peer, span) while letting cancellation follow the
				// caller's origCtx instead.
				if kind == "row" || inTx {
					tx.Statement.Context = valueCarryContext{Context: origCtx, values: actx}
				} else {
					tx.Statement.Context = actx
				}
				if attempt > 0 {
					// Every gorm processor is gated on a clean tx.Error, so a retry
					// must clear the previous attempt's verdict or the processor
					// would return it without re-running the statement. The first
					// attempt keeps gorm's own rule: an error already on the chain
					// skips the processor.
					tx.Error = nil
				}
				attempt++
				fn(tx)
				return tx.Error
			})
			// Propagate the guard's error onto tx.Error when it is a protection
			// rejection OR when fn never set tx.Error — the latter happens when a
			// fault injector short-circuited the attempt before fn ran, leaving the
			// injected error otherwise dropped. When fn ran and failed, tx.Error is
			// already set and is left untouched.
			if err != nil && (chain.IsRejection(err) || tx.Error == nil) {
				_ = tx.AddError(err)
			}
		}
		if err := s.p.Replace(s.name, wrapped); err != nil {
			return err
		}
	}
	return nil
}

// runGuard executes call under exec via [chain.Run] for the operation op,
// treating two kinds of error as normal outcomes: gorm.ErrRecordNotFound ("no
// rows") and a constraint verdict — the database definitively rejected the
// statement, so the dependency is healthy. Neither trips the breaker nor
// triggers a retry, while both are returned to the caller verbatim. A real op
// error propagates through the executor (feeding retry/breaker); the rejection
// sentinels are returned as-is so ApplyCallbacks' wrapper can put them on
// tx.Error.
//
// translator is the dialect's ErrorTranslator (nil when the dialect has none).
// It is used ONLY to classify: unlike gorm's global TranslateError, it does not
// rewrite the error the caller receives.
//
// No retry class is declared here: gorm drivers expose no common transient
// vocabulary (a constraint verdict is permanent, while a connection failure is
// driver-specific), and database/sql already retries driver.ErrBadConn
// internally. A retry schedule configured for a gorm label therefore still runs
// once, which the document owner controls.
func runGuard(ctx context.Context, exec chain.Executor, op chain.Operation,
	translator gorm.ErrorTranslator, call func(context.Context) error) error {
	opts := []chain.RunOption{
		// A missing row is a normal query result.
		chain.AsSuccess(gorm.ErrRecordNotFound),
		// Usage errors are OURS: the statement never reached a server (a missing
		// WHERE, an unsupported relation, an invalid destination), so they are
		// no evidence against the database.
		chain.AnswerIf(isLocalVerdict),
	}
	if translator != nil {
		// A constraint violation IS the server's answer: the request was
		// refused, the connection and the database are healthy.
		opts = append(opts, chain.AnswerIf(func(err error) bool {
			return isConstraintVerdict(translator, err)
		}))
	}
	_, err := chain.Run(ctx, exec, op,
		func(actx context.Context, peer chain.Peer) (struct{}, error) {
			return struct{}{}, call(actx)
		},
		opts...)
	return err
}

// localSentinels are gorm's own refusals: errors it raises while building or
// validating the statement, before any server verdict exists. They are the
// caller's (or the ORM's) problem, never the endpoint's.
var localSentinels = []error{
	gorm.ErrInvalidTransaction,
	gorm.ErrNotImplemented,
	gorm.ErrMissingWhereClause,
	gorm.ErrUnsupportedRelation,
	gorm.ErrPrimaryKeyRequired,
	gorm.ErrModelValueRequired,
	gorm.ErrModelAccessibleFieldsRequired,
	gorm.ErrSubQueryRequired,
	gorm.ErrInvalidData,
	gorm.ErrUnsupportedDriver,
	gorm.ErrRegistered,
	gorm.ErrInvalidField,
	gorm.ErrEmptySlice,
	gorm.ErrDryRunModeUnsupported,
	gorm.ErrInvalidDB,
	gorm.ErrInvalidValue,
	gorm.ErrInvalidValueOfLength,
	gorm.ErrPreloadNotAllowed,
}

// isLocalVerdict reports whether err is one of gorm's own refusals (see
// [localSentinels]).
func isLocalVerdict(err error) bool {
	for _, sentinel := range localSentinels {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}

// isConstraintVerdict reports whether the dialect translates err to one of
// gorm's constraint sentinels. The translation is done on the SIDE — the
// original error is what the caller keeps — which is why this asks the dialect
// rather than enabling gorm's TranslateError globally: flipping that option
// would replace every matching error with the sentinel, breaking callers that
// inspect the driver's own type.
func isConstraintVerdict(translator gorm.ErrorTranslator, err error) bool {
	translated := translator.Translate(err)
	return errors.Is(translated, gorm.ErrDuplicatedKey) ||
		errors.Is(translated, gorm.ErrForeignKeyViolated) ||
		errors.Is(translated, gorm.ErrCheckConstraintViolated)
}

// valueCarryContext inherits Done/Deadline/Err from Context (the caller's
// context) while delegating Value lookups to values (the attempt's context,
// carrying the round's peer address and OTel span). Used by gorm:row so an
// unconsumed *sql.Row/*sql.Rows outlives the attempt's timeout cancel.
type valueCarryContext struct {
	context.Context
	values context.Context
}

func (c valueCarryContext) Value(key any) any {
	return c.values.Value(key)
}
