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

// guard.go is the "command seam" concept of this starter: the per-RPC
// resilience guard, wired as gRPC client interceptors on the SDK's dial
// options. It mirrors starter-tdengine's guardedConn and starter-elasticsearch's
// resilience round-tripper — the guard rides the transport the SDK actually
// uses, so every Milvus RPC (collection, index, search, insert, ...) is
// protected without any opt-in at the call site.
//
// The interceptors are also this starter's naming seam: each one builds the
// RPC's semantic identity ([operation], defined below) and passes it
// EXPLICITLY as the operation argument to [chain.Executor.Execute], so the
// resilience layer inside the executor — the single emitter — names the span,
// the db.client.* metrics and the access log from it. It emits nothing itself.
// and the access log from it. It emits nothing itself.

package StarterMilvus

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"github.com/milvus-io/milvus-sdk-go/v2/merr"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/grpc"
)

// guardSlot carries the call chain [NewClient] applies. The interceptors
// consult it on every RPC; before that it is transparent (nil chain) — the same
// shape as starter-tdengine's clientSlot.
type guardSlot struct {
	mu    sync.RWMutex
	chain InnerCall
	prop  traffic.Propagator
}

// apply installs the chain the interceptors route through, with the process
// traffic convention each call's operation records.
func (s *guardSlot) apply(chain InnerCall, prop traffic.Propagator) {
	s.mu.Lock()
	s.chain = chain
	s.prop = prop
	s.mu.Unlock()
}

// wrap installs a custom layer over the current head.
func (s *guardSlot) wrap(wrap func(InnerCall) InnerCall) {
	s.mu.Lock()
	s.chain = wrap(s.chain)
	s.mu.Unlock()
}

// load returns the applied chain, or nil before [NewClient] applies it, along
// with the process traffic convention.
func (s *guardSlot) load() (InnerCall, traffic.Propagator) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.chain, s.prop
}

// InnerCall is the seam every RPC runs through, one chain per client. The SDK
// carries the guard on its gRPC interceptor chain, so this interface is the
// ONLY way to modify what happens under it. Install a custom layer with
// [Client.SetCallWrapper].
//
// Release follows the chain protocol; [Client.Destroy] is the head's
// Release(true).
type InnerCall interface {
	// Unary opens a unary call declared as op, with invoke doing the RPC.
	Unary(ctx context.Context, op chain.Operation, invoke func(context.Context) error) error
	// Stream opens a stream declared as op, with invoke opening it.
	Stream(ctx context.Context, op chain.Operation, invoke func(context.Context) (grpc.ClientStream, error)) (grpc.ClientStream, error)
	// Release releases the layer's own resources, then hands releaseRaw to the
	// layer under it.
	Release(releaseRaw bool) error
}

// RawCall is the adapter layer at the tail: it runs invoke with the context the
// layers above derived. It holds no resource of its own.
type RawCall struct{}

// NewRawCall builds the adapter tail.
func NewRawCall() *RawCall { return &RawCall{} }

// Release is the protocol's pass-through: the connection is closed by
// [Client.Destroy], not the chain.
func (r *RawCall) Release(bool) error { return nil }

// Unary opens the call with the per-round context.
func (r *RawCall) Unary(ctx context.Context, _ chain.Operation, invoke func(context.Context) error) error {
	return invoke(ctx)
}

// Stream opens the stream with the per-round context.
func (r *RawCall) Stream(ctx context.Context, _ chain.Operation, invoke func(context.Context) (grpc.ClientStream, error)) (grpc.ClientStream, error) {
	return invoke(ctx)
}

// GuardCall is the governed layer: it names the service on the operation and
// runs the RPC under the client's executor. It owns the executor, so its
// Release closes it.
type GuardCall struct {
	next    InnerCall
	exec    chain.Executor
	service string
}

// NewGuardCall builds the guarded layer over next. exec may be nil (a bare
// client in tests): the RPC then runs inline.
func NewGuardCall(next InnerCall, exec chain.Executor, service string) *GuardCall {
	return &GuardCall{next: next, exec: exec, service: service}
}

// Unary runs one unary call under the executor.
func (g *GuardCall) Unary(ctx context.Context, op chain.Operation, invoke func(context.Context) error) error {
	op.Service = g.service
	_, err := chain.Run(ctx, g.exec, op, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Unary(ctx, op, invoke)
	}, milvusOptions...)
	return err
}

// Stream opens one stream under the executor.
func (g *GuardCall) Stream(ctx context.Context, op chain.Operation, invoke func(context.Context) (grpc.ClientStream, error)) (grpc.ClientStream, error) {
	op.Service = g.service
	return chain.Run(ctx, g.exec, op, func(ctx context.Context, _ chain.Peer) (grpc.ClientStream, error) {
		return g.next.Stream(ctx, op, invoke)
	}, milvusOptions...)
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

// lazyDialOptions returns the SDK's DefaultGrpcOpts minus its first entry
// grpc.WithBlock(): without WithBlock grpc.DialContext does not wait for the
// connection, so construction never touches the backend and gRPC connects
// lazily on the first RPC.
func lazyDialOptions() []grpc.DialOption {
	return append([]grpc.DialOption{}, client.DefaultGrpcOpts[1:]...)
}

// guardDialOptions returns the gRPC dial options that route every RPC through
// the slot's executor once applied. The SDK skips its own DefaultGrpcOpts when
// custom DialOptions are supplied, so they are re-added first (keepalive,
// connect backoff, 2GB recv limit) — the starter's options are additive, not a
// replacement. It starts from lazyDialOptions.
func guardDialOptions(slot *guardSlot) []grpc.DialOption {
	opts := lazyDialOptions()
	opts = append(opts,
		grpc.WithChainUnaryInterceptor(unaryGuard(slot)),
		grpc.WithChainStreamInterceptor(streamGuard(slot)),
	)
	return opts
}

// unaryGuard returns the unary interceptor: each call runs inside
// exec.Execute, so a rate limiter rejects or an open circuit short-circuits
// the RPC before it is attempted.
//
// The identity is built here, where the gRPC method is in hand, and passed
// EXPLICITLY as the operation argument to exec.Execute: the executor reads the
// operation at Execute entry, so one call's signals cover every attempt,
// retries included.
func unaryGuard(slot *guardSlot) grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string, req, reply any,
		cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
	) error {
		if c, prop := slot.load(); c != nil {
			op := operation(ctx, prop, method)
			return c.Unary(ctx, op, func(ctx context.Context) error {
				return invoker(ctx, method, req, reply, cc, opts...)
			})
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// milvusOptions is the call-outcome declaration every RPC shares: a request
// Milvus definitively rejected is normal, and a condition the SDK marks
// transient is retry-eligible. Both are returned verbatim.
var milvusOptions = []chain.RunOption{
	chain.AnswerIf(isClientError),
	chain.RetryOn(isRetryableError),
}

// retryableSentinels are the SDK's errors carrying retriable=true: a dependency
// that is not ready / unavailable / throttled, or a collection still loading.
// They are listed as sentinels rather than read through merr.IsRetryableErr,
// which only recognises an unwrapped milvusError.
var retryableSentinels = []error{
	merr.ErrServiceNotReady,
	merr.ErrServiceUnavailable,
	merr.ErrServiceRequestLimitExceeded,
	merr.ErrServiceRateLimit,
	merr.ErrCollectionNotFullyLoaded,
	merr.ErrPartitionNotFullyLoaded,
}

// isRetryableError reports whether the SDK classifies the failure as transient.
func isRetryableError(err error) bool {
	for _, sentinel := range retryableSentinels {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}

// isClientError reports whether Milvus gave a DEFINITE verdict on the request —
// an unknown collection/partition/database/field, an invalid parameter, a
// privilege decision — rather than a condition of the cluster. The SDK exposes
// these as sentinel values (unwrapped from its cockroachdb/errors wrapper by
// errors.Is), not as one class, so the set is listed explicitly.
//
// The list is deliberately conservative: a sentinel absent from it falls back to
// the default and counts as a downstream fault. That direction is the safe one —
// an unlisted client error is over-counted, never an unhealthy dependency
// silently tolerated. Service/cluster conditions (unavailable, not ready, rate
// limited, node/segment/IO failures, segcore) are intentionally NOT listed.
func isClientError(err error) bool {
	for _, sentinel := range clientErrorSentinels {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}

var clientErrorSentinels = []error{
	merr.ErrCollectionNotFound,
	merr.ErrPartitionNotFound,
	merr.ErrDatabaseNotFound,
	merr.ErrDatabaseInvalidName,
	merr.ErrIndexNotFound,
	merr.ErrIndexNotSupported,
	merr.ErrFieldNotFound,
	merr.ErrFieldInvalidName,
	merr.ErrAliasNotFound,
	merr.ErrAliasCollectionNameConfilct,
	merr.ErrAliasAlreadyExist,
	merr.ErrParameterInvalid,
	merr.ErrIncorrectParameterFormat,
	merr.ErrMissingRequiredParameters,
	merr.ErrInvalidInsertData,
	merr.ErrCheckPrimaryKey,
	merr.ErrNeedAuthenticate,
	merr.ErrPrivilegeNotAuthenticated,
	merr.ErrPrivilegeNotPermitted,
}

// streamGuard returns the stream interceptor: the stream's open (which sends
// the initial request) runs inside exec.Execute. Per-message reads afterwards
// are driven by the caller and not additionally guarded, matching how the
// other client starters guard the request, not the response body.
//
// The identity is built here and passed explicitly to exec.Execute, exactly as
// in [unaryGuard]: the executor reads it at Execute entry, so the stream open's
// signals are named like any other RPC's.
func streamGuard(slot *guardSlot) grpc.StreamClientInterceptor {
	return func(
		ctx context.Context,
		desc *grpc.StreamDesc, cc *grpc.ClientConn,
		method string, streamer grpc.Streamer, opts ...grpc.CallOption,
	) (grpc.ClientStream, error) {
		if c, prop := slot.load(); c != nil {
			op := operation(ctx, prop, method)
			return c.Stream(ctx, op, func(ctx context.Context) (grpc.ClientStream, error) {
				return streamer(ctx, desc, cc, method, opts...)
			})
		}
		return streamer(ctx, desc, cc, method, opts...)
	}
}

// milvusSystem is the value the family's db.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const milvusSystem = "milvus"

// accessTag is the static log tag for the Milvus access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterAppTag].
var accessTag = log.RegisterAppTag("milvus", "access")

// operation is the semantic identity of one Milvus RPC, derived from the gRPC
// method the guard interceptor is handed (guard.go). The Milvus SDK is
// gRPC-based, so the only thing the transport exposes at the guard is the fully
// qualified method path, e.g. "/milvus.proto.milvus.MilvusService/Search".
//
// The operation name is the whole method's last segment ("Search") — a bounded
// word drawn from the SDK's fixed method set. The collection name and the search
// expression are NOT available here (caller-supplied arguments, consumed inside
// the SDK), so nothing unbounded is ever put at risk of becoming a label. The
// full method path rides in detail under the family's own key, reaching the span
// and the log but never a label. The family's vocabulary lives in [wire].
func operation(ctx context.Context, prop traffic.Propagator, method string) chain.Operation {
	name := method
	if i := strings.LastIndex(method, "/"); i >= 0 {
		name = method[i+1:]
	}
	o := chain.DBOp(ctx, prop, milvusSystem, name, "")
	o.Observe.Span.Attrs = append(o.Observe.Span.Attrs, attribute.String("db.method", method))
	o.Observe.Log.Fields = append(o.Observe.Log.Fields, log.String("db.method", method))
	o.Observe.Log.QuietSuccess = true
	o.Observe.Log.Tag = accessTag
	return o
}
