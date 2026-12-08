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
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// mongodbSystem is the value the family's db.system label carries.
const mongodbSystem = "mongodb"

// accessTag is the static log tag for the mongodb access log, registered at
// package init because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("mongodb", "access")

// OpKind says whether an operation mutates state. It decides the retry guard
// below and nothing else.
type OpKind int

const (
	ReadOp OpKind = iota
	WriteOp
)

// InnerCall is the seam every wrapped SDK call runs through, one chain per
// client. The mongo driver exposes no per-command hook, so this interface is
// the ONLY way to modify what happens under the client's wrapped methods.
//
// The seam carries only the error: each client method owns its typed result and
// captures it in fn, so the interface stays generic-free and implementable from
// outside the package. The default chain is the guarded layer ([GuardCall])
// over a raw adapter ([RawCall]); install a custom layer with
// [Client.SetCallWrapper].
//
// Release follows the chain protocol: every layer takes away its OWN resources
// and passes the flag to the layer under it; [Client.Destroy] is the head's
// Release(true).
type InnerCall interface {
	// Run executes one SDK call declared as kind/op/ns, with fn doing the
	// actual work under the per-round context.
	Run(ctx context.Context, kind OpKind, op, ns string, fn func(context.Context) error) error
	// Release releases the layer's own resources, then hands releaseRaw to
	// the layer under it.
	Release(releaseRaw bool) error
}

// RawCall is the adapter layer at the tail: it runs fn with the context the
// layers above derived. It holds no resource of its own.
type RawCall struct{}

// NewRawCall builds the adapter tail.
func NewRawCall() *RawCall { return &RawCall{} }

// Release is the protocol's pass-through: the raw client is disconnected by
// [Client.Destroy], not the chain.
func (r *RawCall) Release(bool) error { return nil }

// Run executes fn with the per-round context.
func (r *RawCall) Run(ctx context.Context, _ OpKind, _, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}

// GuardCall is the governed layer: it builds each call's identity, applies the
// retry guards, and runs the call under the client's executor (observe → rate
// limit/breaker → fault). It owns the executor, so its Release closes it.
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
// Reads outside a transaction follow the configured policy as usual. A nil
// executor (hand-built, governance off) runs fn inline.
type GuardCall struct {
	next        InnerCall
	exec        chain.Executor
	service     string
	prop        traffic.Propagator
	retryWrites bool
}

// NewGuardCall builds the guarded layer over next. exec may be nil (a bare
// client in tests): the call then runs inline.
func NewGuardCall(next InnerCall, exec chain.Executor, service string,
	prop traffic.Propagator, retryWrites bool) *GuardCall {
	return &GuardCall{next: next, exec: exec, service: service, prop: prop, retryWrites: retryWrites}
}

// Run declares and executes one call.
func (g *GuardCall) Run(ctx context.Context, kind OpKind, op, ns string, fn func(context.Context) error) error {
	if g.exec == nil {
		return fn(ctx)
	}
	o := chain.DBOp(ctx, g.prop, mongodbSystem, op, ns)
	o.Service = g.service
	o.Observe.Log.Tag = accessTag
	if (kind == WriteOp && !g.retryWrites) || inTransaction(ctx) {
		ctx = resilience.NoRetry(ctx)
	}
	_, err := chain.Run(ctx, g.exec, o, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Run(ctx, kind, op, ns, fn)
	})
	return err
}

// Release releases the layer under it, then closes the executor this layer
// owns when the teardown is full.
func (g *GuardCall) Release(releaseRaw bool) error {
	err := g.next.Release(releaseRaw)
	if releaseRaw && g.exec != nil {
		_ = g.exec.Close()
	}
	return err
}

// run adapts one typed SDK call onto the client's chain: the seam carries only
// the error, so the typed result is captured here and returned after the chain
// finishes (including any retry rounds).
func run[T any](ctx context.Context, c *Client, k OpKind, op, ns string,
	fn func(context.Context) (T, error)) (T, error) {
	var res T
	err := c.chain.Run(ctx, k, op, ns, func(ctx context.Context) error {
		var err error
		res, err = fn(ctx)
		return err
	})
	return res, err
}

// inTransaction reports whether ctx carries a session with a transaction in
// flight. The SDK stages the session in the ctx itself (mongo.WithSession),
// so this sees every transaction, however it was started — our wrapper's or
// a raw session's.
func inTransaction(ctx context.Context) bool {
	sess := mongo.SessionFromContext(ctx)
	return sess != nil && sess.TransactionRunning()
}
