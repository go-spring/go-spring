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

// run.go is the call seam: every wrapped operation runs through one chain per
// client. The chain's guarded layer declares the operation and routes it
// through the resilience executor; the raw tail runs the closure.

package StarterIoTDB

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
)

// InnerCall is the seam every wrapped IoTDB operation runs through, one chain
// per client. Install a custom layer with [Client.SetCallWrapper].
//
// Release follows the chain protocol; [Client.Destroy] is the head's
// Release(true).
type InnerCall interface {
	// Run executes one call declared as op, with fn doing the work under the
	// per-round context.
	Run(ctx context.Context, op chain.Operation, fn func(context.Context) error) error
	// Release releases the layer's own resources, then hands releaseRaw to
	// the layer under it.
	Release(releaseRaw bool) error
}

// RawCall is the adapter layer at the tail: it runs fn with the context the
// layers above derived. It holds no resource of its own.
type RawCall struct{}

// NewRawCall builds the adapter tail.
func NewRawCall() *RawCall { return &RawCall{} }

// Run executes fn with the per-round context.
func (r *RawCall) Run(ctx context.Context, _ chain.Operation, fn func(context.Context) error) error {
	return fn(ctx)
}

// Release is the protocol's pass-through: the pool is closed by
// [Client.Destroy], not the chain.
func (r *RawCall) Release(bool) error { return nil }

// GuardCall is the governed layer: it names the service on the operation and
// runs the call under the client's executor. It owns the executor, so its
// Release closes it.
type GuardCall struct {
	next    InnerCall
	exec    chain.Executor
	service string
}

// NewGuardCall builds the guarded layer over next. exec may be nil (a bare
// client in tests): the call then runs inline.
func NewGuardCall(next InnerCall, exec chain.Executor, service string) *GuardCall {
	return &GuardCall{next: next, exec: exec, service: service}
}

// Run executes one call under the executor.
func (g *GuardCall) Run(ctx context.Context, op chain.Operation, fn func(context.Context) error) error {
	op.Service = g.service
	_, err := chain.Run(ctx, g.exec, op, func(attemptCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Run(attemptCtx, op, fn)
	}, callOptions...)
	return err
}

// Release releases the layer under it, then closes the executor this layer owns
// when the teardown is full.
func (g *GuardCall) Release(releaseRaw bool) error {
	err := g.next.Release(releaseRaw)
	if releaseRaw && g.exec != nil {
		_ = g.exec.Close()
	}
	return err
}
