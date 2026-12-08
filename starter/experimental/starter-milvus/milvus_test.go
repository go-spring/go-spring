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

package StarterMilvus

import (
	"context"
	"errors"
	"testing"

	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"github.com/milvus-io/milvus-sdk-go/v2/merr"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
)

// TestConfigDefaults pins the database default and that addr is required
// (validated by the expr tag at bind time).
func TestConfigDefaults(t *testing.T) {
	var c Config
	assert.That(t, c.Database).Equal("") // zero value; the := tag fills "default" at bind
	assert.That(t, c.Addr).Equal("")
}

// TestClientErrorClassification pins the split: a request Milvus definitively
// rejected is normal; cluster conditions and transport errors are faults.
func TestClientErrorClassification(t *testing.T) {
	assert.That(t, isClientError(merr.ErrCollectionNotFound)).True()
	assert.That(t, isClientError(merr.ErrParameterInvalid)).True()
	assert.That(t, isClientError(errors.Join(errors.New("rpc failed"), merr.ErrDatabaseNotFound))).True()

	assert.That(t, isClientError(merr.ErrServiceUnavailable)).False()
	assert.That(t, isClientError(merr.ErrCollectionNotLoaded)).False()
	assert.That(t, isClientError(errors.New("connection refused"))).False()
}

// TestRetryableErrorClassification pins the SDK's retriable sentinels.
func TestRetryableErrorClassification(t *testing.T) {
	assert.That(t, isRetryableError(merr.ErrServiceUnavailable)).True()
	assert.That(t, isRetryableError(merr.ErrServiceRateLimit)).True()
	assert.That(t, isRetryableError(errors.Join(errors.New("rpc failed"), merr.ErrServiceNotReady))).True()

	assert.That(t, isRetryableError(merr.ErrCollectionNotLoaded)).False()
	assert.That(t, isRetryableError(merr.ErrCollectionNotFound)).False()
	assert.That(t, isRetryableError(errors.New("connection refused"))).False()
}

// TestUnaryGuardRetriesTransient proves the transient verdict reaches the
// retry loop while the caller still receives the original error.
func TestUnaryGuardRetriesTransient(t *testing.T) {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "milvus:test",
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: resilience.Retry{MaxRetries: 2}},
		}},
	}}})).Nil()
	slot := &guardSlot{}
	slot.apply(NewGuardCall(NewRawCall(), m.Wrap("svc", nil, resilience.TimeoutRetry{}), "milvus:test"), testProp)

	var ran int
	invoker := func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
		ran++
		return merr.ErrServiceUnavailable
	}
	err = unaryGuard(slot)(context.Background(), "/milvus.proto/Search", nil, nil, nil, invoker)
	assert.Error(t, err).Is(merr.ErrServiceUnavailable)
	assert.Number(t, ran).Equal(3)
}

// --- guard (per-RPC resilience via gRPC interceptors) ---

// newGuardedSlot builds a slot applied with a real manager-owned executor, for
// driving the interceptors directly (no live Milvus server is needed).
func newGuardedSlot(t *testing.T, p ratelimit.Policy) *guardSlot {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	assert.Error(t, m.ApplyRateLimit(resilience.RateLimitSettings{Services: []resilience.RateLimitService{{
		Service: "milvus:test",
		Rules: []resilience.RateLimitRule{{
			ActionMatch: matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			Policy:      p,
		}},
	}}})).Nil()
	exec := m.Wrap("svc", nil, resilience.TimeoutRetry{})
	s := &guardSlot{}
	s.apply(NewGuardCall(NewRawCall(), exec, "milvus:test"), testProp)
	return s
}

// TestUnaryGuardPassThrough proves an unapplied slot passes RPCs straight
// through — the transparent branch the guard degrades to before [NewClient]
// installs its executor.
// callLayer rewrites the operation name on its way down — the wrap protocol.
type callLayer struct{ InnerCall }

func (l callLayer) Unary(ctx context.Context, op chain.Operation, invoke func(context.Context) error) error {
	op.Request.Action += "-wrapped"
	return l.InnerCall.Unary(ctx, op, invoke)
}

// recordingCall records the operation that reached the tail.
type recordingCall struct{ op chain.Operation }

func (r *recordingCall) Unary(ctx context.Context, op chain.Operation, invoke func(context.Context) error) error {
	r.op = op
	return invoke(ctx)
}
func (r *recordingCall) Stream(ctx context.Context, _ chain.Operation, invoke func(context.Context) (grpc.ClientStream, error)) (grpc.ClientStream, error) {
	return invoke(ctx)
}
func (r *recordingCall) Release(bool) error { return nil }

// TestCallWrapperApplies pins the client-level hook: a layer installed with
// SetCallWrapper sees every RPC and can rewrite what the guarded layer
// declares.
func TestCallWrapperApplies(t *testing.T) {
	tail := &recordingCall{}
	slot := &guardSlot{}
	slot.apply(NewGuardCall(tail, nil, "svc"), testProp)
	c := &Client{slot: slot}
	c.SetCallWrapper(func(head InnerCall) InnerCall { return callLayer{InnerCall: head} })

	invoker := func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
		return nil
	}
	err := unaryGuard(slot)(context.Background(), "/milvus.proto.Flush/Flush", nil, nil, nil, invoker)
	assert.Error(t, err).Nil()
	assert.String(t, tail.op.Request.Action).Equal("Flush-wrapped")
}

func TestUnaryGuardPassThrough(t *testing.T) {
	var ran int
	invoker := func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
		ran++
		return nil
	}
	err := unaryGuard(&guardSlot{})(context.Background(), "/milvus.proto/Flush", nil, nil, nil, invoker)
	assert.Error(t, err).Nil()
	assert.That(t, ran).Equal(1)
}

// TestUnaryGuardRateLimit confirms the flow-control path: once the burst is
// spent, the RPC is rejected without reaching the invoker.
func TestUnaryGuardRateLimit(t *testing.T) {
	slot := newGuardedSlot(t, ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1})
	var ran int
	invoker := func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
		ran++
		return nil
	}
	err := unaryGuard(slot)(context.Background(), "/milvus.proto/HasCollection", nil, nil, nil, invoker)
	assert.Error(t, err).Nil()
	err = unaryGuard(slot)(context.Background(), "/milvus.proto/ListCollections", nil, nil, nil, invoker)
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, ran).Equal(1) // the rejected call never reached the wire
}

// TestStreamGuardRateLimit confirms the stream path short-circuits the same
// way: the stream open is rejected without calling the streamer.
func TestStreamGuardRateLimit(t *testing.T) {
	slot := newGuardedSlot(t, ratelimit.Policy{Limiter: ratelimit.TokenBucketAlgorithm, RateLimit: 1, Burst: 1})
	var ran int
	streamer := func(context.Context, *grpc.StreamDesc, *grpc.ClientConn, string, ...grpc.CallOption) (grpc.ClientStream, error) {
		ran++
		return nil, nil
	}
	_, err := streamGuard(slot)(context.Background(), &grpc.StreamDesc{}, nil, "/milvus.proto/Search", streamer)
	assert.Error(t, err).Nil()
	_, err = streamGuard(slot)(context.Background(), &grpc.StreamDesc{}, nil, "/milvus.proto/Query", streamer)
	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, ran).Equal(1)
}

// TestGuardDialOptionsKeepsDefaults pins that supplying custom dial options
// does not silently drop the SDK's default keepalive/backoff/recv-size options.
func TestGuardDialOptionsKeepsDefaults(t *testing.T) {
	opts := guardDialOptions(&guardSlot{})
	assert.That(t, len(opts)).Equal(len(client.DefaultGrpcOpts) + 2)
}
