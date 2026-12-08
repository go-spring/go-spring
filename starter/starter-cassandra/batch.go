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

// batch.go is the "batch handle" concept of this starter: the curated wrapper
// over gocql's batch builder, the per-batch chain behind it, and the two layers
// that chain is made of. A batch is one governed call, exactly like a
// statement — the same chain, the same executor, the same declaration — with
// the identity op "batch" and an empty statement: a batch is several statements
// (gocql exposes them as Entries) and no single text identifies the batch.

package StarterCassandra

import (
	"context"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
)

// InnerBatch is the terminal-execution seam a batch's traffic runs through,
// mirroring [InnerQuery]: gocql offers no hook or plugin point, so this
// interface is the ONLY way to modify what happens under the Batch terminal
// methods.
//
// The default chain is the guarded layer ([GuardBatch]) over a raw adapter
// ([RawBatch]), and [Client.SetBatchWrapper] is where a custom layer goes: implement
// this interface (embed the head you are handed to inherit the methods you do
// not care about) and return your layer wrapping it. The wrapper is held by the
// client, so every batch that client creates carries it. The chain under the
// layer keeps doing its job — the executor still protects every call.
//
// Release follows the chain protocol: every layer takes away its OWN resources
// and hands the flag to the layer under it. A batch holds no resource of its
// own beyond the driver statement, so every layer's Release is a pass-through —
// the session is released by [Client.Close].
type InnerBatch interface {
	// Exec executes the batch synchronously.
	Exec(ctx context.Context) error
	// ExecCAS executes the batch as a light-weight transaction, returning
	// whether it was applied and the result iterator (nil when rejected).
	ExecCAS(ctx context.Context, dest ...any) (bool, *gocql.Iter, error)
	// MapExecCAS executes the batch as a light-weight transaction, scanning the
	// first row into m.
	MapExecCAS(ctx context.Context, m map[string]any) (bool, *gocql.Iter, error)
	// Release releases the layer's own resources, then hands releaseRaw to the
	// layer under it.
	Release(releaseRaw bool) error
}

// Batch is the curated batch handle [Client.NewBatch] returns. It owns the
// batch state (the shared [RawBatch] node) and the execution chain assembled by
// [Client.NewBatch]; its terminal methods are ctx-first and run through the
// chain, so a batch can never execute without governance.
//
// The surface mirrors [Query]: Query accumulates statements, the configurators
// (Consistency, SerialConsistency, WithTimestamp) return the wrapper, and
// execution is Exec/ExecCAS/MapExecCAS. Everything else gocql exposes on a
// batch — trace, observer, retry policy, speculative execution, timestamp
// defaults, metadata getters — is deliberately absent, so no batch call can
// bypass the chain. RetryPolicy is absent for the same reason as on [Query]:
// retries belong to the governance layer alone.
//
// A custom layer is configured once on the client ([Client.SetBatchWrapper]) and is
// installed over every batch chain the client assembles; the chain is private
// and cannot be replaced afterwards.
//
// A handle is per-call and not safe for concurrent use.
type Batch struct {
	// state is the batch state, shared with the chain tail: configurators
	// mutate it here, the tail executes it. It is a named field rather than an
	// embedded one so the tail's terminal methods are NOT promoted onto the
	// handle.
	state *RawBatch
	// chain is the execution chain this batch's terminal calls run through; it
	// is assembled by [Client.NewBatch] (the guarded layer over the raw tail,
	// wrapped by any layers the caller installed).
	chain InnerBatch
}

// Query adds a statement to the batch and stays on the wrapper.
func (b *Batch) Query(stmt string, values ...any) *Batch {
	b.state.raw.Query(stmt, values...)
	return b
}

// Consistency sets the batch's consistency level and stays on the wrapper.
func (b *Batch) Consistency(c gocql.Consistency) *Batch {
	b.state.raw.SetConsistency(c)
	return b
}

// SerialConsistency sets the batch's serial consistency level (used by LWT/CAS
// batches) and stays on the wrapper.
func (b *Batch) SerialConsistency(c gocql.SerialConsistency) *Batch {
	b.state.raw.SerialConsistency(c)
	return b
}

// WithTimestamp sets the batch's write timestamp and stays on the wrapper.
func (b *Batch) WithTimestamp(timestamp int64) *Batch {
	b.state.raw.WithTimestamp(timestamp)
	return b
}

// Exec executes the batch, atomically by default. On rejection (rate-limit or
// open circuit) the batch is never attempted.
func (b *Batch) Exec(ctx context.Context) error { return b.chain.Exec(ctx) }

// ExecCAS executes the batch as a light-weight transaction, returning whether
// it was applied and the result iterator (nil when rejected). A batch that was
// not applied comes back as applied=false with a nil error, as in gocql.
func (b *Batch) ExecCAS(ctx context.Context, dest ...any) (bool, *gocql.Iter, error) {
	return b.chain.ExecCAS(ctx, dest...)
}

// MapExecCAS executes the batch as a light-weight transaction, scanning the
// first row into m. The applied flag lands in m as gocql's own method does.
func (b *Batch) MapExecCAS(ctx context.Context, m map[string]any) (bool, *gocql.Iter, error) {
	return b.chain.MapExecCAS(ctx, m)
}

// RawBatch is the adapter layer at the tail of a batch's chain: it owns the
// driver batch and executes each terminal call with the context the layers
// above derived, staging that context on a shallow copy (gocql's session
// methods carry no ctx). It holds no resource of its own — see [InnerBatch]
// for why its Release is a pass-through.
type RawBatch struct {
	raw     *gocql.Batch
	session *gocql.Session
}

// NewRawBatch wraps a driver batch as the [InnerBatch] tail of its chain.
func NewRawBatch(session *gocql.Session, raw *gocql.Batch) *RawBatch {
	return &RawBatch{raw: raw, session: session}
}

// Release is the protocol's pass-through: a batch holds no resource; the
// session is released by [Client.Close].
func (r *RawBatch) Release(bool) error { return nil }

func (r *RawBatch) Exec(ctx context.Context) error {
	return r.session.ExecuteBatch(r.raw.WithContext(ctx))
}

func (r *RawBatch) ExecCAS(ctx context.Context, dest ...any) (bool, *gocql.Iter, error) {
	return r.session.ExecuteBatchCAS(r.raw.WithContext(ctx), dest...)
}

func (r *RawBatch) MapExecCAS(ctx context.Context, m map[string]any) (bool, *gocql.Iter, error) {
	return r.session.MapExecuteBatchCAS(r.raw.WithContext(ctx), m)
}

// GuardBatch is the guarded layer: it builds each terminal call's identity —
// op "batch" with an empty statement — and runs the call under the resilience
// executor, which applies rate limiting, breaking and bulkheading and emits the
// batch's span, metrics and access log from the one point that sees the whole
// call, retries included. One instance is built per batch in [Client.NewBatch];
// its executor's lifetime is the session's, so the executor is closed by
// [Client.Close], not here. [NewGuardBatch] builds it.
type GuardBatch struct {
	exec    chain.Executor
	service string // the governance label the executor was built for
	next    InnerBatch
	prop    traffic.Propagator
}

// NewGuardBatch builds the guarded layer over next, running every terminal call
// under exec. service is the label exec was built for; each call states it on
// its operation so a layer outside exec (the fault layer) matches the same
// service.
func NewGuardBatch(next InnerBatch, exec chain.Executor, service string, prop traffic.Propagator) *GuardBatch {
	return &GuardBatch{exec: exec, service: service, next: next, prop: prop}
}

// op builds one call's identity: op "batch", an empty statement (no single text
// identifies a multi-statement batch), this starter's access-log tag and the
// service label. chain.DBOp supplies the family vocabulary and traffic class.
func (g *GuardBatch) op(ctx context.Context) chain.Operation {
	o := chain.DBOp(ctx, g.prop, cassandraSystem, "batch", "")
	o.Observe.Log.Tag = accessTag
	o.Service = g.service
	return o
}

// Release hands releaseRaw to the layer under it — the executor is shared by
// every call of the client and closed with the session (see [Client.Close]), so
// this layer has nothing of its own to take away.
func (g *GuardBatch) Release(releaseRaw bool) error { return g.next.Release(releaseRaw) }

func (g *GuardBatch) Exec(ctx context.Context) error {
	_, err := chain.Run(ctx, g.exec, g.op(ctx),
		func(ctx context.Context, _ chain.Peer) (struct{}, error) { return struct{}{}, g.next.Exec(ctx) },
		callOptions...)
	return err
}

// casResult carries the two CAS outputs through the chain's single return slot.
type casResult struct {
	applied bool
	iter    *gocql.Iter
}

func (g *GuardBatch) ExecCAS(ctx context.Context, dest ...any) (bool, *gocql.Iter, error) {
	res, err := chain.Run(ctx, g.exec, g.op(ctx),
		func(ctx context.Context, _ chain.Peer) (casResult, error) {
			applied, iter, err := g.next.ExecCAS(ctx, dest...)
			return casResult{applied: applied, iter: iter}, err
		},
		callOptions...)
	return res.applied, res.iter, err
}

func (g *GuardBatch) MapExecCAS(ctx context.Context, m map[string]any) (bool, *gocql.Iter, error) {
	res, err := chain.Run(ctx, g.exec, g.op(ctx),
		func(ctx context.Context, _ chain.Peer) (casResult, error) {
			applied, iter, err := g.next.MapExecCAS(ctx, m)
			return casResult{applied: applied, iter: iter}, err
		},
		callOptions...)
	return res.applied, res.iter, err
}
