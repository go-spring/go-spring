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

// run.go is the governed core: the ONE place an SDK call is placed inside
// the chain. The mongo driver v2 exposes no per-command hook (see the package
// note in client.go), so governance rides this function and the wrapper types
// in client.go and cursor.go route every wrapped method through it.

package StarterMongoDB

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/log"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// mongodbSystem is the value the family's db.system label carries.
const mongodbSystem = "mongodb"

// accessTag is the static log tag for the mongodb access log, registered at
// package init because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("mongodb", "access")

// opKind says whether an operation mutates state. It decides the retry guard
// below and nothing else.
type opKind int

const (
	read opKind = iota
	write
)

// run executes one SDK call under c's executor. op is the server command name
// (the db.operation every signal carries); ns is the namespace the command
// targets, kept as the statement because the filter itself is open-ended and
// may hold user data.
//
// Two retry guards, both narrowing (see [resilience.NoRetry]):
//
//   - A write is never re-run by the governance layer unless the instance
//     opted in (retry-writes). The SDK's own retryable writes deduplicate on
//     the server by txnNumber; a governance retry re-runs the whole call as a
//     NEW command, so an insert whose reply was lost would land twice.
//   - Inside a transaction nothing re-runs, reads included: the SDK already
//     re-runs the whole transaction callback on a transient error, and a
//     governance retry inside it would interleave with that.
//
// Reads outside a transaction follow the configured policy as usual. A Client
// with no executor (hand-built, governance off) runs fn inline.
func run[T any](ctx context.Context, c *Client, k opKind, op, ns string,
	fn func(context.Context) (T, error)) (T, error) {
	if c.exec == nil {
		return fn(ctx)
	}
	o := chain.DBOp(ctx, c.prop, mongodbSystem, op, ns)
	o.Service = c.serviceLabel
	o.Observe.Log.Tag = accessTag
	if (k == write && !c.retryWrites) || inTransaction(ctx) {
		ctx = resilience.NoRetry(ctx)
	}
	return chain.Run(ctx, c.exec, o, func(ctx context.Context, _ chain.Peer) (T, error) {
		return fn(ctx)
	})
}

// inTransaction reports whether ctx carries a session with a transaction in
// flight. The SDK stages the session in the ctx itself (mongo.WithSession),
// so this sees every transaction, however it was started — our wrapper's or
// a raw session's.
func inTransaction(ctx context.Context) bool {
	sess := mongo.SessionFromContext(ctx)
	return sess != nil && sess.TransactionRunning()
}
