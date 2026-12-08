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

package StarterPulsarProducer

import (
	"context"
	"strings"
	"testing"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-pulsar/common"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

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
	op := decl(context.Background(), testProp, trace.SpanKindProducer, "send", "persistent://public/default/orders")
	assert.String(t, op.Request.Action).Equal("send persistent://public/default/orders")
	assert.String(t, op.Observe.Metric.Name).Equal("messaging.client")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("messaging.system=pulsar,messaging.operation=send")
	assert.That(t, op.Observe.Log.Tag == common.AccessTag).True()
}

// TestOperationTopicStaysOutOfLabels is the cardinality guard: a topic must
// reach the span and the log but never a metric label, or the series multiply
// without bound. It is asserted on Attrs because Attrs is what labels are built
// from.
func TestOperationTopicStaysOutOfLabels(t *testing.T) {
	op := decl(context.Background(), testProp, trace.SpanKindConsumer, "process", "persistent://public/default/orders")
	for _, a := range op.Observe.Metric.Attrs {
		assert.That(t, string(a.Key) == "messaging.destination.name").False()
	}
	assert.String(t, attrsLine(detailAttrs(op))).Equal("messaging.destination.name=persistent://public/default/orders")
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
	const maxDetail = 512
	op := decl(context.Background(), testProp, trace.SpanKindProducer, "send", strings.Repeat("t", maxDetail+50))
	assert.Number(t, len(detailAttrs(op)[0].Value.AsString())).Equal(maxDetail)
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

// okPulsarProducer satisfies the producer surface the publisher touches:
// Topic() before the send, Send() inside it.
type okPulsarProducer struct {
	pulsar.Producer
	topic string
	ran   int
}

func (p *okPulsarProducer) Topic() string { return p.topic }

func (p *okPulsarProducer) Send(context.Context, *pulsar.ProducerMessage) (pulsar.MessageID, error) {
	p.ran++
	return nil, nil
}

// TestPublisherRunsInlineWithoutObserver proves a client with no observer
// attached (a hand-built one) still publishes: the send runs inline.
func TestPublisherRunsInlineWithoutObserver(t *testing.T) {
	prod := &okPulsarProducer{topic: "t"}
	cl := &fakePulsarClient{producer: prod}
	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	p := &Publisher{cl: cl, prop: prop}
	p.publish = messaging.PublishChain(p.send, messaging.EnsureID, messaging.LoadTest(prop))
	if err := p.Publish(context.Background(), "t", &messaging.Message{Payload: []byte("x")}); err != nil {
		t.Fatalf("publish without an observer must run inline: %v", err)
	}
	if prod.ran != 1 {
		t.Fatalf("send ran %d times, want 1", prod.ran)
	}
}

// fakePulsarClient is a stand-in for the client bean; CreateProducer returns
// the canned producer.
type fakePulsarClient struct {
	pulsar.Client
	producer pulsar.Producer
}

func (c *fakePulsarClient) CreateProducer(pulsar.ProducerOptions) (pulsar.Producer, error) {
	return c.producer, nil
}

func (c *fakePulsarClient) Close() {}
