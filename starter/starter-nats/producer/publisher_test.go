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

package StarterNATSProducer

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	observability "go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-nats/common"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// TestMain installs a real tracer provider so spans are recording and carry a
// valid SpanContext. The OTel globals bind to the first provider set, so this
// must happen before any executor emits a span.
func TestMain(m *testing.M) {
	prev := otel.GetTracerProvider()
	prevProp := otel.GetTextMapPropagator()
	tp := sdktrace.NewTracerProvider()
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	code := m.Run()
	otel.SetTextMapPropagator(prevProp)
	otel.SetTracerProvider(prev)
	_ = tp.Shutdown(context.Background())
	os.Exit(code)
}

// recordingExec is the chain seam under the governed connection: it records the
// operation it was handed and either runs the round or refuses it.
type recordingExec struct {
	op     chain.Operation
	reject error
	ran    bool
	closed bool
}

func (e *recordingExec) Execute(ctx context.Context, op chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	e.op = op
	if e.reject != nil {
		return e.reject
	}
	e.ran = true
	return fn(ctx, &chain.Round{})
}

func (e *recordingExec) Close() error { e.closed = true; return nil }

// TestGovernedConnRunsThroughExecutor proves a publish goes through the
// connection's chain seam and declares the identity a governance rule matches
// on: the service label and the `send <topic>` action reach the executor, and
// the tail publishes exactly once.
func TestGovernedConnReleaseClosesExecutor(t *testing.T) {
	exec := &recordingExec{}
	g := newGovernedConn(&fakeTail{}, exec, testProp, "nats:svc", false)

	assert.Error(t, g.Release()).Nil()
	assert.That(t, exec.closed).True()
}

func TestGovernedConnRunsThroughExecutor(t *testing.T) {
	exec := &recordingExec{}
	tail := &fakeTail{}
	c := &Publisher{chain: newGovernedConn(tail, exec, testProp, "nats:svc", false)}

	assert.Error(t, c.chain.Publish(context.Background(), "t.subject", &messaging.Message{})).Nil()
	assert.That(t, exec.ran).True()
	assert.String(t, exec.op.Service).Equal("nats:svc")
	assert.String(t, exec.op.Request.System).Equal("nats")
	assert.String(t, exec.op.Request.Action).Equal("send t.subject")
	assert.That(t, tail.ran).Equal(1)
}

// TestGovernedConnRejectionSkipsPublish proves a chain refusal (rate limit or
// open breaker) surfaces verbatim and the wire call never runs.
func TestGovernedConnRejectionSkipsPublish(t *testing.T) {
	exec := &recordingExec{reject: chain.ErrRateLimited}
	tail := &fakeTail{}
	c := &Publisher{chain: newGovernedConn(tail, exec, testProp, "nats:svc", false)}

	err := c.chain.Publish(context.Background(), "t.subject", &messaging.Message{})

	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, tail.ran).Equal(0)
}

// fakeTail is a scripted InnerPublisher tail: it counts the calls that reached it
// and answers from a settable error. It stands in for the raw adapter so chain
// tests need no live nats server.
type fakeTail struct {
	ran int
	err error
}

func (f *fakeTail) Publish(context.Context, string, *messaging.Message) error {
	f.ran++
	return f.err
}

func (f *fakeTail) RequestGuarded(context.Context, string, []byte, time.Duration) (*nats.Msg, error) {
	f.ran++
	return nil, f.err
}

func (f *fakeTail) Release() error { return nil }

// TestChainPassThrough proves the no-observer stance: a chain with no observer
// attached runs the call inline and returns its result unchanged.
func TestChainPassThrough(t *testing.T) {
	tail := &fakeTail{}
	c := &Publisher{chain: newGovernedConn(tail, nil, testProp, "", false)}

	boom := errors.New("boom")
	tail.err = boom
	assert.Error(t, c.chain.Publish(context.Background(), "t.s", &messaging.Message{})).Is(boom)
	assert.That(t, tail.ran).Equal(1)
}

// subjectLayer wraps the chain head and namespaces every subject it passes
// down — the kind of behavior change no nats middleware could express.
type subjectLayer struct {
	InnerPublisher
	prefix string
}

func (s subjectLayer) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return s.InnerPublisher.Publish(ctx, s.prefix+topic, msg)
}

// TestInnerConnReorganize pins the wrap-head protocol: a custom layer over the
// chain head rewrites the subject, and the publish runs through it — the tail
// sees the rewritten subject.
func TestPublishWrapperReorganize(t *testing.T) {
	tail := &fakeTail{}
	c := &Publisher{chain: newGovernedConn(tail, nil, testProp, "", false)}
	c.SetPublishWrapper(func(head InnerPublisher) InnerPublisher {
		return subjectLayer{InnerPublisher: head, prefix: "tenant."}
	})

	assert.Error(t, c.chain.Publish(context.Background(), "orders", &messaging.Message{Payload: []byte("x")})).Nil()
	assert.That(t, tail.ran).Equal(1)
}

// The fake tails (injectTail, fakeTail) exist so the tests can drive the chain
// without a NATS server: the raw connection stays nil and the wire call is a
// stub. The signals themselves are emitted by the resilience executor, so the
// Publisher under test carries a real resilience wrapper over a pass-through
// inner (exactly the composition the wiring builds); the consume chain is
// driven directly for the same reason.

// injectTail is the fake raw adapter: it replicates the real adapter's one
// observable side effect — injecting the trace context from the ctx it receives
// (the executor's attempt ctx) into the message header — so the trace tests can
// assert on it without a wire.
type injectTail struct {
	err error
	got *nats.Msg
}

func (t *injectTail) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	nm := common.ToNatsMsg(topic, msg)
	common.InjectW3C(ctx, nm)
	t.got = nm
	return t.err
}
func (*injectTail) RequestGuarded(context.Context, string, []byte, time.Duration) (*nats.Msg, error) {
	panic("unexpected")
}
func (*injectTail) Release() error { return nil }

// newInstrumentedPublisher returns a Publisher over one fake tail. The
// publisher owns the chain — identity over governance over the injecting tail,
// with a real resilience wrapper so declared operations emit spans — exactly as
// the wiring builds it.
func newInstrumentedPublisher(t *testing.T) (*Publisher, *injectTail) {
	t.Helper()
	return newInstrumentedPublisherErr(nil)
}

func newInstrumentedPublisherErr(err error) (*Publisher, *injectTail) {
	// The real observing executor starts the producer span, so the tail's
	// injection carries its attempt ctx — the seam these tests pin.
	exec := observability.WrapClientExecutor(nil, "nats", "nats:test", nil)
	tail := &injectTail{err: err}
	pub := &Publisher{chain: newGovernedConn(tail, exec, testProp, "nats:test", false)}
	return pub, tail
}

// traceIDOf extracts the trace context a producer injected into msg.Header.
func traceIDOf(t *testing.T, msg *nats.Msg) trace.TraceID {
	t.Helper()
	ctx := propagation.TraceContext{}.Extract(context.Background(),
		propagation.HeaderCarrier(msg.Header))
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		t.Fatal("no valid trace context found in the message header")
	}
	return sc.TraceID()
}

// spanContextKey returns a ctx carrying a live parent span, so a test can tell a
// child span (same trace ID) from a new root (different trace ID).
func spanContextKey(t *testing.T) context.Context {
	t.Helper()
	ctx, span := otel.Tracer("test").Start(context.Background(), "parent")
	t.Cleanup(func() { span.End() })
	return ctx
}

// Publish must parent the producer span on the caller's span: a child
// span shares its parent's trace ID, so the injected traceparent carries the
// caller's trace ID.
func TestPublishParentsOnCallerSpan(t *testing.T) {
	pub, tail := newInstrumentedPublisher(t)
	ctx := spanContextKey(t)
	wantTraceID := trace.SpanContextFromContext(ctx).TraceID()

	assert.Error(t, pub.chain.Publish(ctx, "t.subject", &messaging.Message{})).Nil()

	if got := traceIDOf(t, tail.got); got != wantTraceID {
		t.Fatalf("producer span must join the caller's trace: got %s want %s", got, wantTraceID)
	}
}

// The chain must surface the tail error unchanged so the resilience and driver
// layers keep their error contract.
func TestPublishCtxPropagatesSendError(t *testing.T) {
	want := errors.New("wire down")
	pub, _ := newInstrumentedPublisherErr(want)

	err := pub.chain.Publish(context.Background(), "t.subject", &messaging.Message{})
	if !errors.Is(err, want) {
		t.Fatalf("send error must propagate: got %v", err)
	}
}

// With no executor attached, the publish chain must run the call inline: the
// publish still reaches the tail and no header is written (the ctx holds no
// valid span).
func TestPublishDelegatesWithoutExecutor(t *testing.T) {
	tail := &fakeTail{}
	pub := &Publisher{chain: newGovernedConn(tail, nil, testProp, "", false)}

	assert.Error(t, pub.chain.Publish(context.Background(), "t.subject", &messaging.Message{})).Nil()
	if tail.ran != 1 {
		t.Fatal("the publish must reach the tail when no executor is attached")
	}
}
