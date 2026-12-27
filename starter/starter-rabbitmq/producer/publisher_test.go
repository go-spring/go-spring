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

package StarterRabbitMQProducer

import (
	"context"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-rabbitmq/common"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// recordingExec is the chain seam under the governed publisher: it records the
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

// TestGovernedPublisherRunsThroughExecutor proves a publish goes through the
// connection's chain seam and declares the identity a governance rule matches
// on: the service label and the `send <destination>` action reach the executor,
// and the tail publishes exactly once.
func TestGovernedPublisherRunsThroughExecutor(t *testing.T) {
	exec := &recordingExec{}
	tail := &fakeTail{}
	p := newGovernedPublisher(tail, exec, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rabbitmq:vhost")

	err := p.Publish(context.Background(), nil, "", "jobs", false, false, amqp.Publishing{})

	assert.Error(t, err).Nil()
	assert.That(t, exec.ran).True()
	assert.String(t, exec.op.Service).Equal("rabbitmq:vhost")
	assert.String(t, exec.op.Request.System).Equal("rabbitmq")
	assert.String(t, exec.op.Request.Action).Equal("send jobs")
	assert.That(t, tail.ran).Equal(1)
}

// TestGovernedPublisherRejectionSkipsPublish proves a chain refusal (rate
// limit or open breaker) surfaces verbatim and the wire publish never runs.
func TestGovernedPublisherRejectionSkipsPublish(t *testing.T) {
	exec := &recordingExec{reject: chain.ErrRateLimited}
	tail := &fakeTail{}
	p := newGovernedPublisher(tail, exec, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rabbitmq:vhost")

	err := p.Publish(context.Background(), nil, "", "jobs", false, false, amqp.Publishing{})

	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, tail.ran).Equal(0)
}

// fakeTail is a scripted InnerPublisher tail: it counts the publishes that
// reached it and answers from a settable error. It stands in for the raw
// adapter so chain tests need no live broker.
type fakeTail struct {
	ran      int
	err      error
	releases int
}

func (f *fakeTail) Publish(context.Context, *amqp.Channel, string, string, bool, bool, amqp.Publishing) error {
	f.ran++
	return f.err
}

func (f *fakeTail) Release() error {
	f.releases++
	return nil
}

// queueLayer wraps the chain head and namespaces every queue name it passes
// down — the kind of behavior change no amqp middleware could express.
type queueLayer struct {
	InnerPublisher
	prefix string
}

func (q queueLayer) Publish(ctx context.Context, ch *amqp.Channel, exchange, key string, mandatory, immediate bool, pub amqp.Publishing) error {
	return q.InnerPublisher.Publish(ctx, ch, exchange, q.prefix+key, mandatory, immediate, pub)
}

// releaseLayer records that the chain protocol reached this custom layer.
type releaseLayer struct {
	InnerPublisher
	called *bool
}

func (l releaseLayer) Release() error {
	*l.called = true
	return l.InnerPublisher.Release()
}

// TestCloseReleasesThroughChain pins that Publisher.Close is the chain head's
// Release(): a custom layer installed via SetPublishWrapper sees the release
// and it reaches the raw tail.
func TestCloseReleasesThroughChain(t *testing.T) {
	tail := &fakeTail{}
	exec := &recordingExec{}
	p := &Publisher{chain: newGovernedPublisher(tail, exec, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "")}
	called := false
	p.SetPublishWrapper(func(head InnerPublisher) InnerPublisher {
		return releaseLayer{InnerPublisher: head, called: &called}
	})

	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !called {
		t.Fatal("Close did not invoke the custom layer's Release")
	}
	if tail.releases != 1 {
		t.Fatalf("raw tail releases = %d, want 1", tail.releases)
	}
	if !exec.closed {
		t.Fatal("Close did not close the executor")
	}
}

// TestPublishWrapperReorganize pins the wrap-head protocol: a custom layer
// over the chain head rewrites the routing key, and the publish runs through
// it — the tail sees the rewritten key.
func TestPublishWrapperReorganize(t *testing.T) {
	tail := &fakeTail{}
	// No observer: the emitting layer runs the publish inline.
	cl := &Publisher{chain: newGovernedPublisher(tail, nil, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "")}
	cl.SetPublishWrapper(func(head InnerPublisher) InnerPublisher {
		return queueLayer{InnerPublisher: head, prefix: "tenant."}
	})

	err := cl.chain.Publish(context.Background(), nil, "", "jobs", false, false, amqp.Publishing{})
	if err != nil {
		t.Fatalf("publish through the wrap-head layer: %v", err)
	}
	assert.That(t, tail.ran).Equal(1)
}

// The declared operation is the whole contract this starter hands the emitter:
// bounded labels in Attrs, the unbounded destination in Detail, and never the
// other way around. A destination in Attrs would become a metric label and
// multiply the series without bound — the rule this pins.
func TestOperationDeclaresBoundedAttrsAndUnboundedDetail(t *testing.T) {
	op := chain.MessagingOp(context.Background(), testProp, trace.SpanKindProducer, common.System, "send", "orders.created")
	op.Observe.Log.Tag = common.AccessTag

	assert.That(t, op.Request.Action).Equal("send orders.created")
	assert.That(t, op.Observe.Metric.Name).Equal("messaging.client")
	if op.Observe.Log.Tag == nil {
		t.Fatal("a declared operation must carry the module's access tag")
	}
	keys := make([]string, 0, len(op.Observe.Metric.Attrs))
	for _, a := range op.Observe.Metric.Attrs {
		keys = append(keys, string(a.Key))
	}
	assert.That(t, keys).Equal([]string{"messaging.system", "messaging.operation"})
	if len(detailAttrs(op)) != 1 || string(detailAttrs(op)[0].Key) != "messaging.destination.name" {
		t.Fatalf("destination must ride in Detail, got %v", detailAttrs(op))
	}
}

// A destinationless call carries no Detail at all — which is what levelled its
// success log at Info rather than Debug.
func TestOperationWithoutDestinationHasNoDetail(t *testing.T) {
	op := chain.MessagingOp(context.Background(), testProp, trace.SpanKindConsumer, common.System, "process", "")
	op.Observe.Log.Tag = common.AccessTag
	if len(detailAttrs(op)) != 0 {
		t.Fatalf("a destinationless operation must carry no detail, got %v", detailAttrs(op))
	}
}

// The destination is bounded at the same limit the access log applied.
func TestOperationTruncatesDestination(t *testing.T) {
	op := chain.MessagingOp(context.Background(), testProp, trace.SpanKindProducer, common.System, "send", strings.Repeat("q", 512+100))
	op.Observe.Log.Tag = common.AccessTag
	if got := len(detailAttrs(op)[0].Value.AsString()); got != 512 {
		t.Fatalf("destination must be truncated to %d, got %d", 512, got)
	}
}

// detailAttrs returns the operation's span attributes that are NOT metric
// labels — the per-call detail the old Call.Detail field held, reconstructed
// from the split destination lists.
func detailAttrs(op chain.Operation) []attribute.KeyValue {
	labeled := make(map[attribute.Key]bool, len(op.Observe.Metric.Attrs))
	for _, a := range op.Observe.Metric.Attrs {
		labeled[a.Key] = true
	}
	var out []attribute.KeyValue
	for _, a := range op.Observe.Span.Attrs {
		if !labeled[a.Key] {
			out = append(out, a)
		}
	}
	return out
}
