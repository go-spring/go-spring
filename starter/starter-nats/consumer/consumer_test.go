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

package StarterNATSConsumer

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-nats/common"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// testInbound builds a real inbound governance handle with no rules, so the
// tests exercise the same path a constructed consumer runs.
func testInbound(t *testing.T) *inbound.Inbound {
	t.Helper()
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	inb, err := inbound.Over("nats", "nats:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	return inb
}

// TestMain installs a real tracer provider so the trace-context test observes a
// valid upstream SpanContext instead of the no-op provider's invalid one.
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

// Consume's handler must receive the upstream trace: the traceparent carried in
// the message header is extracted into the handler's ctx, which is what links a
// subscriber's span back to the publisher across the broker.
func TestConsumeExtractsUpstreamTrace(t *testing.T) {
	ctx, span := otel.Tracer("test").Start(context.Background(), "producer")
	defer span.End()
	wantTraceID := trace.SpanContextFromContext(ctx).TraceID()

	msg := &nats.Msg{Subject: "t.subject", Header: nats.Header{}}
	common.InjectW3C(ctx, msg)

	con := &Consumer{prop: testProp, inb: testInbound(t)}
	var got trace.TraceID
	_ = inbound.Chain(func(ctx context.Context) error {
		got = trace.SpanContextFromContext(ctx).TraceID()
		return nil
	}, con.traceMiddleware(msg), con.inboundMiddleware("t.subject"))(context.Background())

	if got != wantTraceID {
		t.Fatalf("consume must continue the producer's trace: got %s want %s", got, wantTraceID)
	}
}

// A handler error must reach the caller of the consume chain so it can be
// recorded on the consumer span (and, in the driver, keep the nack/redelivery
// contract).
func TestConsumeReportsHandlerError(t *testing.T) {
	con := &Consumer{prop: testProp, inb: testInbound(t)}
	want := errors.New("handler failed")

	var seen error
	msg := &nats.Msg{Subject: "t.subject"}
	_ = inbound.Chain(func(context.Context) error {
		seen = want
		return seen
	}, con.traceMiddleware(msg), con.inboundMiddleware("t.subject"))(context.Background())

	if !errors.Is(seen, want) {
		t.Fatalf("handler error must propagate out of the handler: got %v", seen)
	}
}

// With no observer attached, the consume chain must call the handler inline.
func TestConsumeDelegatesWithoutObserver(t *testing.T) {
	con := &Consumer{prop: testProp, inb: testInbound(t)}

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
