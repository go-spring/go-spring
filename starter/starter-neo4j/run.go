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

// run.go is the governed core: the ONE place a driver call is placed inside
// the chain. The driver exposes no per-command hook (its Config carries only
// loggers and routers), and neo4j.ExecuteQuery is a package-level generic
// function no method wrapper can intercept, so governance rides this function
// and the wrapper types in client.go and result.go route every wrapped call
// through it. ExecuteQuery[T] lives here too because Go has no generic
// methods — it is the one governed entry that cannot be a method on Client.
// Every call's identity is [operation], also here — a declaration only — the signals (span, duration metrics, access log) are emitted by the resilience layer.

package StarterNeo4j

import (
	"context"
	"errors"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
)

// OpKind says who retries a call: the governance layer follows the configured
// policy for an auto-commit call, and steps aside for a call inside a
// transaction because the driver already re-runs the whole transaction.
type OpKind int

const (
	// AutoCommit is a call that stands on its own — a statement run outside
	// any transaction, a connectivity check. It may write, so the governance
	// layer re-runs it per the configured retry policy only when the instance
	// set retry-writes. (A page of a statement's result is never re-run; see
	// [pull].)
	AutoCommit OpKind = iota

	// InTransaction is a call that is not re-run: a managed transaction
	// (ExecuteRead/ExecuteWrite/ExecuteQuery) or one message of an explicit
	// transaction (BEGIN/RUN/COMMIT). A governance retry would re-run a
	// managed transaction as a NEW transaction or re-issue a message on a
	// transaction that is already over, so it is narrowed away (see
	// [resilience.NoRetry]); timeout, breaker and limiter still apply. The
	// driver's own transaction retry is pinned to zero (see
	// [DefaultDriver.CreateClient]), so inside a transaction a transient
	// failure is never retried by anyone.
	InTransaction
)

// InnerCall is the seam every wrapped driver call runs through, one chain per
// client. The driver exposes no per-command hook, so this interface is the ONLY
// way to modify what happens under the client's wrapped methods.
//
// The seam carries only the error: each client method owns its typed result and
// captures it in fn, so the interface stays generic-free and implementable from
// outside the package. The default chain is the guarded layer ([GuardCall])
// over a raw adapter ([RawCall]); install a custom layer with
// [Client.SetCallWrapper].
//
// Release follows the chain protocol; [Client.Close] is the head's
// Release().
type InnerCall interface {
	// Run executes one driver call declared as kind/op/cypher, with fn doing
	// the actual work under the per-round context.
	Run(ctx context.Context, kind OpKind, op, cypher string, fn func(context.Context) error) error
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
}

// RawCall is the adapter layer at the tail: it runs fn with the context the
// layers above derived. It holds no resource of its own.
type RawCall struct{}

// NewRawCall builds the adapter tail.
func NewRawCall() *RawCall { return &RawCall{} }

// Release is the protocol's pass-through: the raw driver is closed by
// [Client.Close], not the chain.
func (r *RawCall) Release() error { return nil }

// Run executes fn with the per-round context.
func (r *RawCall) Run(ctx context.Context, _ OpKind, _, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}

// GuardCall is the governed layer: it builds each call's identity, applies the
// transaction retry guard, and runs the call under the client's executor. It
// owns the executor, so its Release closes it.
type GuardCall struct {
	next        InnerCall
	exec        chain.Executor
	service     string
	prop        traffic.Propagator
	retryWrites bool
}

// NewGuardCall builds the guarded layer over next.
func NewGuardCall(next InnerCall, exec chain.Executor, service string, prop traffic.Propagator, retryWrites bool) *GuardCall {
	return &GuardCall{next: next, exec: exec, service: service, prop: prop, retryWrites: retryWrites}
}

// Run declares and executes one call.
func (g *GuardCall) Run(ctx context.Context, kind OpKind, op, cypher string, fn func(context.Context) error) error {
	o := operation(ctx, g.prop, op, cypher)
	o.Service = g.service
	// A transaction is never re-run; an auto-commit statement may write, so it
	// is never re-run either unless the instance opted in with retry-writes.
	if kind == InTransaction || !g.retryWrites {
		o.NoRetry = true
	}
	if kind == InTransaction {
		ctx = resilience.NoRetry(ctx)
	}
	_, err := chain.Run(ctx, g.exec, o, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Run(ctx, kind, op, cypher, fn)
	}, neo4jOptions...)
	return err
}

// Release tears down the layer under it, then closes the executor this layer owns.
func (g *GuardCall) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}

// run adapts one typed driver call onto the client's chain: the seam carries
// only the error, so the typed result is captured here and returned after the
// chain finishes (including any retry rounds).
func run[T any](ctx context.Context, c *Client, k OpKind, op, cypher string,
	fn func(context.Context) (T, error)) (T, error) {
	var res T
	err := c.chain.Run(ctx, k, op, cypher, func(ctx context.Context) error {
		var err error
		res, err = fn(ctx)
		return err
	})
	return res, err
}

// neo4jOptions is the call-outcome declaration every governed call shares: a
// client error is a normal outcome, a transient error is retry-eligible where
// the retry policy applies at all (see [OpKind]).
var neo4jOptions = []chain.RunOption{
	chain.AnswerIf(isClientError),
	chain.RetryOn(isRetriableError),
}

// isRetriableError reports whether Neo4j classified the failure as transient
// (TransientError), which is the driver's own "another attempt is meaningful"
// verdict.
func isRetriableError(err error) bool {
	var ne *neo4j.Neo4jError
	return errors.As(err, &ne) && ne.IsRetriable()
}

// isClientError reports whether a query error is Neo4j's DEFINITE answer about
// the request — a Cypher syntax error, a constraint violation, an invalid
// parameter — rather than evidence that the database is unhealthy. The driver
// classifies those as ClientError; they must neither trip the breaker nor
// trigger a retry, while transient/database errors and transport failures stay
// downstream faults. The error is still returned to the caller verbatim.
//
// The IsRetriable exclusion is not redundancy: the driver also marks a few
// ClientError codes retriable (AuthorizationExpired, cluster NotALeader), and
// those must reach the retry loop instead of being tolerated as final answers.
func isClientError(err error) bool {
	var ne *neo4j.Neo4jError
	return errors.As(err, &ne) && ne.Classification() == "ClientError" && !ne.IsRetriable()
}

// ExecuteQuery is the instrumented counterpart of neo4j.ExecuteQuery: the same
// arguments, but taking the starter's [Client] so the call runs under that
// client's executor as ONE governed call (op "executeQuery"). It stays a
// package-level function because Go has no generic methods.
//
// The query runs inside a managed transaction (see [InTransaction]), so the
// governance layer applies timeout, breaker and limiter but never a second
// run of the whole query. The statements the callback issues are the driver's
// own and are
// not individually governed; code that wants per-statement identity drives a
// [Session] instead.
func ExecuteQuery[T any](
	ctx context.Context,
	client *Client,
	query string,
	parameters map[string]any,
	newResultTransformer func() neo4j.ResultTransformer[T],
	settings ...neo4j.ExecuteQueryConfigurationOption,
) (T, error) {
	return run(ctx, client, InTransaction, "executeQuery", query, func(ctx context.Context) (T, error) {
		return neo4j.ExecuteQuery(ctx, client.raw, query, parameters, newResultTransformer, settings...)
	})
}

// neo4jSystem is the value the family's db.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const neo4jSystem = "neo4j"

// accessTag is the static log tag for the neo4j access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag(neo4jSystem, "access")

// operation is the semantic identity of one neo4j operation. op names the
// operation; summary is the Cypher text. The family's vocabulary lives in
// [wire]; this starter supplies only what only it knows.
func operation(ctx context.Context, prop traffic.Propagator, op, summary string) chain.Operation {
	o := chain.DBOp(ctx, prop, neo4jSystem, op, summary)
	o.Observe.Log.Tag = accessTag
	return o
}
