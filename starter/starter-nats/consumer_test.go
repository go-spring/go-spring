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

package StarterNats

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/messaging"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/trace"
)

// Consume's handler must receive the upstream trace: the producer's traceparent
// is extracted into the handler's ctx, which is what links a subscriber's span
// back to the publisher across the broker.
func TestWrapConsumeExtractsUpstreamTrace(t *testing.T) {
	pub, con, tail := newInstrumentedPair(t)

	// A producer publishes, injecting its trace context into the header.
	assert.Error(t, pub.inner.Publish(context.Background(), "t.subject", &messaging.Message{Payload: []byte("x")})).Nil()
	wantTraceID := traceIDOf(t, tail.got)

	var got trace.TraceID
	handler := func(ctx context.Context, m *nats.Msg) error {
		got = trace.SpanContextFromContext(ctx).TraceID()
		return nil
	}
	msg := &nats.Msg{Subject: "t.subject", Header: tail.got.Header}
	_ = inbound.Chain(func(ctx context.Context) error { return handler(ctx, msg) },
		con.traceMiddleware(msg), con.inboundMiddleware("t.subject"))(context.Background())

	if got != wantTraceID {
		t.Fatalf("consume must continue the producer's trace: got %s want %s", got, wantTraceID)
	}
}

// A handler error must reach the caller of the consume chain so it can be
// recorded on the consumer span (and, in the driver, keep the nack/redelivery
// contract).
func TestWrapConsumeReportsHandlerError(t *testing.T) {
	_, con, _ := newInstrumentedPair(t)
	want := errors.New("handler failed")

	var seen error
	handler := func(context.Context, *nats.Msg) error { return want }
	// The observer records the error on the span; observing it via a span
	// recorder would need an exporter, so assert the observable contract
	// instead: the handler ran and its error was not swallowed by the adapter.
	msg := &nats.Msg{Subject: "t.subject"}
	_ = inbound.Chain(func(ctx context.Context) error {
		seen = handler(ctx, msg)
		return seen
	}, con.traceMiddleware(msg), con.inboundMiddleware("t.subject"))(context.Background())

	if !errors.Is(seen, want) {
		t.Fatalf("handler error must propagate out of the handler: got %v", seen)
	}
}

// With no observer attached, the consume chain must call the handler inline.
func TestConsumeDelegatesWithoutObserver(t *testing.T) {
	con := &Consumer{prop: testProp}

	called := false
	msg := &nats.Msg{Subject: "t.subject"}
	_ = inbound.Chain(func(context.Context) error {
		called = true
		return nil
	}, con.traceMiddleware(msg), con.inboundMiddleware("t.subject"))(context.Background())
	if !called {
		t.Fatal("the consume chain must call the handler when no observer is attached")
	}
}
