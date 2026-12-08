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

package StarterNeo4j

import (
	"context"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// result is the slice of neo4j.ResultWithContext the wrapper calls (named for
// the same reason as [session]).
type result interface {
	Keys() ([]string, error)
	NextRecord(ctx context.Context, record **neo4j.Record) bool
	Next(ctx context.Context) bool
	PeekRecord(ctx context.Context, record **neo4j.Record) bool
	Peek(ctx context.Context) bool
	Err() error
	Record() *neo4j.Record
	Collect(ctx context.Context) ([]*neo4j.Record, error)
	Single(ctx context.Context) (*neo4j.Record, error)
	Consume(ctx context.Context) (neo4j.ResultSummary, error)
	IsOpen() bool
}

// Result is a governed cursor over a statement's records: each method that may
// fetch from the server (Next, Peek, Collect, Single, Consume, Records) is a
// PULL under the chain, with the same timeout, breaker and limiter as the
// statement that opened it and the statement's own text as its identity. Keys,
// Err, Record and IsOpen read local state and are plain forwards. A fetch is
// never re-run by the governance layer, whatever the statement's [OpKind]: a
// failed fetch leaves the driver's result in an error state, so a retry
// round would only see the same error again — the guard is the timeout, the
// breaker and the limiter (see [pull]).
type Result struct {
	raw    result
	c      *Client
	cypher string
	k      OpKind
}

// newResult runs the opening statement and wraps the result it returns so the
// fetches that follow are governed as well.
func newResult(ctx context.Context, c *Client, k OpKind, op, cypher string,
	open func(context.Context) (neo4j.ResultWithContext, error)) (*Result, error) {
	raw, err := run(ctx, c, k, op, cypher, open)
	if err != nil {
		return nil, err
	}
	return &Result{raw: raw, c: c, cypher: cypher, k: k}, nil
}

// Raw returns the underlying driver result; calls on it bypass governance.
func (r *Result) Raw() neo4j.ResultWithContext { return r.raw.(neo4j.ResultWithContext) }

// pull runs one fetch of the result under the chain. Never re-run, whatever
// the statement's kind: the driver's result keeps its first error
// (resultWithContext.Next/Peek return false for good once r.err is set), so a
// retry round would only read the same error again while costing a round of
// breaker evidence and retry budget. The guard on a fetch is the timeout, the
// breaker and the limiter.
func pull[T any](ctx context.Context, r *Result, fn func(context.Context) (T, error)) (T, error) {
	ctx = resilience.NoRetry(ctx)
	return run(ctx, r.c, r.k, "pull", r.cypher, fn)
}

// Keys returns the names of the record fields. Local state; sends nothing.
func (r *Result) Keys() ([]string, error) { return r.raw.Keys() }

// NextRecord fetches the next record into record, if any. It returns false at
// the end of the result or on error; call Err to tell them apart.
func (r *Result) NextRecord(ctx context.Context, record **neo4j.Record) bool {
	ok, _ := pull(ctx, r, func(ctx context.Context) (bool, error) {
		return r.raw.NextRecord(ctx, record), r.raw.Err()
	})
	return ok
}

// Next fetches the next record and stages it for Record. It returns false at
// the end of the result or on error; call Err to tell them apart.
func (r *Result) Next(ctx context.Context) bool {
	ok, _ := pull(ctx, r, func(ctx context.Context) (bool, error) {
		return r.raw.Next(ctx), r.raw.Err()
	})
	return ok
}

// PeekRecord fetches the next record without advancing, if any.
func (r *Result) PeekRecord(ctx context.Context, record **neo4j.Record) bool {
	ok, _ := pull(ctx, r, func(ctx context.Context) (bool, error) {
		return r.raw.PeekRecord(ctx, record), r.raw.Err()
	})
	return ok
}

// Peek reports whether another record is available without advancing.
func (r *Result) Peek(ctx context.Context) bool {
	ok, _ := pull(ctx, r, func(ctx context.Context) (bool, error) {
		return r.raw.Peek(ctx), r.raw.Err()
	})
	return ok
}

// Err returns the first error seen, if any.
func (r *Result) Err() error { return r.raw.Err() }

// Record returns the record Next last staged.
func (r *Result) Record() *neo4j.Record { return r.raw.Record() }

// Collect fetches every remaining record and closes the result.
func (r *Result) Collect(ctx context.Context) ([]*neo4j.Record, error) {
	return pull(ctx, r, func(ctx context.Context) ([]*neo4j.Record, error) {
		return r.raw.Collect(ctx)
	})
}

// Single fetches exactly one record and closes the result; it fails if there
// is none or more than one.
func (r *Result) Single(ctx context.Context) (*neo4j.Record, error) {
	return pull(ctx, r, func(ctx context.Context) (*neo4j.Record, error) {
		return r.raw.Single(ctx)
	})
}

// Consume discards the remaining records and returns the result summary.
func (r *Result) Consume(ctx context.Context) (neo4j.ResultSummary, error) {
	return pull(ctx, r, func(ctx context.Context) (neo4j.ResultSummary, error) {
		return r.raw.Consume(ctx)
	})
}

// Records iterates the remaining records through [Result.Next], so the whole
// iteration is governed fetch by fetch. The error reported to yield is the
// result's Err; iteration ends when Next reports false.
func (r *Result) Records(ctx context.Context) func(yield func(*neo4j.Record, error) bool) {
	return func(yield func(*neo4j.Record, error) bool) {
		for r.Next(ctx) {
			if !yield(r.Record(), nil) {
				return
			}
		}
		if err := r.Err(); err != nil {
			yield(nil, err)
		}
	}
}

// IsOpen reports whether the result still has records to fetch. Local state;
// sends nothing.
func (r *Result) IsOpen() bool { return r.raw.IsOpen() }
