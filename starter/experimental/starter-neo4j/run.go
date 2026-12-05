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

package StarterNeo4j

import (
	"context"
	"errors"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// opKind says who retries a call: the governance layer follows the configured
// policy for an auto-commit call, and steps aside for a call inside a
// transaction because the driver already re-runs the whole transaction.
type opKind int

const (
	// autoCommit is a call that stands on its own — a statement run outside
	// any transaction, a page of its result, a connectivity check. The
	// governance layer may re-run it per the configured retry policy.
	autoCommit opKind = iota

	// inTransaction is a call whose retry the driver owns: a managed
	// transaction (ExecuteRead/ExecuteWrite/ExecuteQuery, each a retriable
	// transaction whose callback the driver re-runs on a transient error), or
	// one message of an explicit transaction (BEGIN/RUN/COMMIT). A governance
	// retry here would either interleave with the driver's own re-run or
	// re-issue a message on a transaction that is already over, so it is
	// narrowed away (see [resilience.NoRetry]); timeout, breaker and limiter
	// still apply.
	inTransaction
)

// run executes one driver call under c's executor. op is the operation name
// (the db.operation every signal carries); cypher is the statement the call
// runs, kept as the statement because a parameter map may hold user data and
// a transaction callback has no single text at all.
//
// A Client with no executor (hand-built, governance off) runs fn inline.
func run[T any](ctx context.Context, c *Client, k opKind, op, cypher string,
	fn func(context.Context) (T, error)) (T, error) {
	if c.exec == nil {
		return fn(ctx)
	}
	o := operation(ctx, c.prop, op, cypher)
	o.Service = c.serviceLabel
	if k == inTransaction {
		ctx = resilience.NoRetry(ctx)
	}
	return chain.Run(ctx, c.exec, o, func(ctx context.Context, _ chain.Peer) (T, error) {
		return fn(ctx)
	}, neo4jOptions...)
}

// neo4jOptions is the call-outcome declaration every governed call shares: a
// client error is a normal outcome, a transient error is retry-eligible where
// the retry policy applies at all (see [opKind]).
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
// The driver runs the query in a retriable transaction whose callback it
// re-runs itself on a transient error (see [inTransaction]), so the governance
// layer applies timeout, breaker and limiter but never a second run of the
// whole query. The statements the callback issues are the driver's own and are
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
	return run(ctx, client, inTransaction, "executeQuery", query, func(ctx context.Context) (T, error) {
		return neo4j.ExecuteQuery(ctx, client.raw, query, parameters, newResultTransformer, settings...)
	})
}
