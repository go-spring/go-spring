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

package StarterRocketMQProducer

import (
	"context"
	"strings"
	"testing"

	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-rocketmq/common"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// fakeProducerTail is a scripted InnerPublisher tail: it records the messages
// it was handed. It stands in for the raw adapter so chain tests need no
// broker (a full rocketmq.Producer fake would drag in the SDK's internal
// callback types).
type fakeProducerTail struct {
	msgs []*primitive.Message
}

func (f *fakeProducerTail) SendSync(_ context.Context, msg *primitive.Message) (*primitive.SendResult, error) {
	f.msgs = append(f.msgs, msg)
	return &primitive.SendResult{}, nil
}

func (f *fakeProducerTail) Release() error { return nil }

// topicLayer wraps the chain head and namespaces every topic it passes down —
// the kind of behavior change no rocketmq middleware could express.
type topicLayer struct {
	InnerPublisher
	prefix string
}

func (t topicLayer) SendSync(ctx context.Context, msg *primitive.Message) (*primitive.SendResult, error) {
	return t.InnerPublisher.SendSync(ctx, primitive.NewMessage(t.prefix+msg.Topic, msg.Body))
}

// recordingExecutor is the chain seam under the governed producer: it records
// the operation it was handed and either runs the round or refuses it.
type recordingExecutor struct {
	op     chain.Operation
	reject error
	ran    bool
	closed bool
}

func (e *recordingExecutor) Execute(ctx context.Context, op chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	e.op = op
	if e.reject != nil {
		return e.reject
	}
	e.ran = true
	return fn(ctx, &chain.Round{})
}

func (e *recordingExecutor) Close() error { e.closed = true; return nil }

// TestGovernedProducerRunsThroughExecutor proves a publish goes through the
// client's chain seam and declares the identity a governance rule matches on:
// the service label and the `send <topic>` action reach the executor, and the
// tail still sends exactly once.
func TestGovernedProducerReleaseClosesExecutor(t *testing.T) {
	exec := &recordingExecutor{}
	g := newGovernedProducer(&fakeProducerTail{}, exec, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rocketmq:ns1", false)

	assert.Error(t, g.Release()).Nil()
	assert.That(t, exec.closed).True()
}

func TestGovernedProducerRunsThroughExecutor(t *testing.T) {
	exec := &recordingExecutor{}
	tail := &fakeProducerTail{}
	p := newGovernedProducer(tail, exec, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rocketmq:ns1", false)

	_, err := p.SendSync(context.Background(), primitive.NewMessage("orders", []byte("x")))

	assert.Error(t, err).Nil()
	assert.That(t, exec.ran).True()
	assert.String(t, exec.op.Service).Equal("rocketmq:ns1")
	assert.String(t, exec.op.Request.System).Equal("rocketmq")
	assert.String(t, exec.op.Request.Action).Equal("send orders")
	assert.That(t, len(tail.msgs)).Equal(1)
}

// TestGovernedProducerRejectionSkipsSend proves a chain refusal (rate limit or
// open breaker) surfaces verbatim and the broker send is never attempted.
func TestGovernedProducerRejectionSkipsSend(t *testing.T) {
	exec := &recordingExecutor{reject: chain.ErrRateLimited}
	tail := &fakeProducerTail{}
	p := newGovernedProducer(tail, exec, traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rocketmq:ns1", false)

	_, err := p.SendSync(context.Background(), primitive.NewMessage("orders", []byte("x")))

	assert.Error(t, err).Is(chain.ErrRateLimited)
	assert.That(t, len(tail.msgs)).Equal(0)
}

// TestPublishWrapperReorganize pins the wrap-head protocol: a custom layer over
// the guarded producer's chain head rewrites the topic, and the send runs
// through it — the tail sees the rewritten topic.
func TestPublishWrapperReorganize(t *testing.T) {
	fake := &fakeProducerTail{}
	pub := &Publisher{chain: newGovernedProducer(fake, nil,
		traffic.NewDefaultPropagator(traffic.DefaultBinding()), "", false)}
	pub.SetPublishWrapper(func(head InnerPublisher) InnerPublisher {
		return topicLayer{InnerPublisher: head, prefix: "tenant."}
	})

	msg := primitive.NewMessage("orders", []byte("x"))
	_, err := pub.chain.SendSync(context.Background(), msg)
	assert.Error(t, err).Nil()
	assert.That(t, len(fake.msgs)).Equal(1)
	assert.That(t, fake.msgs[0].Topic).Equal("tenant.orders")
}

var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// attrsLine renders attributes as "k=v" pairs in slice order.
func attrsLine(attrs []attribute.KeyValue) string {
	parts := make([]string, 0, len(attrs))
	for _, a := range attrs {
		parts = append(parts, string(a.Key)+"="+a.Value.Emit())
	}
	return strings.Join(parts, ",")
}

// TestOperationDeclaresFamilyVocabulary proves one publish/consume declares the
// identity the emitter needs: the direction for the span name, the family's
// metric prefix, the messaging.* labels and this starter's access-log tag.
func TestOperationDeclaresFamilyVocabulary(t *testing.T) {
	op := decl(context.Background(), testProp, trace.SpanKindProducer, "send", "orders")
	assert.String(t, op.Request.Action).Equal("send orders")
	assert.String(t, op.Observe.Metric.Name).Equal("messaging.client")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("messaging.system=rocketmq,messaging.operation=send")
	assert.That(t, op.Observe.Log.Tag == common.AccessTag).True()
}

// TestOperationTopicStaysOutOfLabels is the cardinality guard: a topic must
// reach the span and the log but never a metric label, or the series multiply
// without bound. It is asserted on Attrs because Attrs is what labels are built
// from.
func TestOperationTopicStaysOutOfLabels(t *testing.T) {
	op := decl(context.Background(), testProp, trace.SpanKindConsumer, "process", "orders")
	for _, a := range op.Observe.Metric.Attrs {
		assert.That(t, string(a.Key) == "messaging.destination.name").False()
	}
	assert.String(t, attrsLine(detailAttrs(op))).Equal("messaging.destination.name=orders")
}

// TestOperationWithoutTopicCarriesNoDetail proves a topicless call carries no
// detail, which is also what levelled its success log at Info rather than Debug
// — the same rule the emitter applies.
func TestOperationWithoutTopicCarriesNoDetail(t *testing.T) {
	assert.Number(t, len(detailAttrs(decl(context.Background(), testProp, trace.SpanKindConsumer, "process", "")))).Equal(0)
}

// TestOperationTruncatesTopic proves a long topic is bounded before it reaches
// the span or the log.
func TestOperationTruncatesTopic(t *testing.T) {
	op := decl(context.Background(), testProp, trace.SpanKindProducer, "send", strings.Repeat("t", 512+50))
	assert.Number(t, len(detailAttrs(op)[0].Value.AsString())).Equal(512)
}

// decl mirrors the production declaration at the call sites.
func decl(ctx context.Context, prop traffic.Propagator, shape trace.SpanKind, word, topic string) chain.Operation {
	op := chain.MessagingOp(ctx, prop, shape, common.System, word, topic)
	op.Observe.Log.Tag = common.AccessTag
	return op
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
