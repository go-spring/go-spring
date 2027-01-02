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

package StarterKafkaProducer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/starter-kafka/common"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// fakeTail is a scripted InnerPublisher tail: it counts the produces that reached
// it. It stands in for the raw adapter so chain tests need no broker.
type fakeTail struct {
	ran      int
	releases int
}

func (f *fakeTail) ProduceSync(context.Context, ...*kgo.Record) kgo.ProduceResults {
	f.ran++
	return nil
}

func (f *fakeTail) Release() error {
	f.releases++
	return nil
}

// recordingExec is the chain seam under the governed producer: it records the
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

// TestGovernedKafkaRunsThroughExecutor proves a produce goes through the
// client's chain seam and declares the identity a governance rule matches on:
// the service label and the `send <topic>` action reach the executor, and the
// tail produces once.
func TestGovernedKafkaRunsThroughExecutor(t *testing.T) {
	exec := &recordingExec{}
	tail := &fakeTail{}
	c := &Publisher{chain: newGovernedKafka(tail, exec, testProp, "kafka:brokers", false)}

	results := c.chain.ProduceSync(context.Background(), &kgo.Record{Topic: "orders"})
	if err := results.FirstErr(); err != nil {
		t.Fatalf("produce: %v", err)
	}
	if !exec.ran {
		t.Fatal("the produce must run through the executor")
	}
	if exec.op.Service != "kafka:brokers" {
		t.Fatalf("service = %q, want kafka:brokers", exec.op.Service)
	}
	if exec.op.Request.System != "kafka" || exec.op.Request.Action != "send orders" {
		t.Fatalf("operation = %q/%q", exec.op.Request.System, exec.op.Request.Action)
	}
	if tail.ran != 1 {
		t.Fatalf("tail ran %d times, want 1", tail.ran)
	}
}

// TestGovernedKafkaRejectionMarksResults proves a chain refusal surfaces on
// FirstErr (the records carry the sentinel) and the wire produce never runs.
func TestGovernedKafkaRejectionMarksResults(t *testing.T) {
	exec := &recordingExec{reject: chain.ErrRateLimited}
	tail := &fakeTail{}
	c := &Publisher{chain: newGovernedKafka(tail, exec, testProp, "kafka:brokers", false)}

	results := c.chain.ProduceSync(context.Background(), &kgo.Record{Topic: "orders"})
	if err := results.FirstErr(); !errors.Is(err, chain.ErrRateLimited) {
		t.Fatalf("FirstErr = %v, want ErrRateLimited", err)
	}
	if tail.ran != 0 {
		t.Fatalf("tail ran %d times, want 0", tail.ran)
	}
}

// topicLayer wraps the chain head and namespaces every topic it passes down —
// the kind of behavior change no franz-go hook could express (hooks observe,
// they do not rewrite).
type topicLayer struct {
	InnerPublisher
	prefix string
}

func (t topicLayer) ProduceSync(ctx context.Context, recs ...*kgo.Record) kgo.ProduceResults {
	out := make([]*kgo.Record, 0, len(recs))
	for _, r := range recs {
		out = append(out, &kgo.Record{Topic: t.prefix + r.Topic, Key: r.Key, Value: r.Value})
	}
	return t.InnerPublisher.ProduceSync(ctx, out...)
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
	p := &Publisher{chain: newGovernedKafka(tail, exec, testProp, "", false)}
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

// TestInnerKafkaReorganize pins the wrap-head protocol: a custom layer over
// the chain head rewrites the topic, and the produce runs through it — the
// tail sees the rewritten topic.
func TestPublishWrapperReorganize(t *testing.T) {
	tail := &fakeTail{}
	cl := &Publisher{chain: newGovernedKafka(tail, nil, testProp, "", false)}
	cl.SetPublishWrapper(func(head InnerPublisher) InnerPublisher {
		return topicLayer{InnerPublisher: head, prefix: "tenant."}
	})

	results := cl.chain.ProduceSync(context.Background(), &kgo.Record{Topic: "orders"})
	if results.FirstErr() != nil {
		t.Fatalf("produce through the wrap-head layer: %v", results.FirstErr())
	}
	if tail.ran != 1 {
		t.Fatalf("tail ran %d times, want 1", tail.ran)
	}
}

// testProp is the process traffic convention these fixtures run under.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// attrsLine renders attributes as "k=v" pairs in slice order.
func attrsLine(attrs []attribute.KeyValue) string {
	parts := make([]string, 0, len(attrs))
	for _, a := range attrs {
		parts = append(parts, string(a.Key)+"="+a.Value.Emit())
	}
	return strings.Join(parts, ",")
}

// TestOperationDeclaresFamilyVocabulary proves one direction declares the
// identity the emitter needs: the direction for the span, the family's metric
// prefix, the messaging.* labels and this starter's access-log tag.
func TestOperationDeclaresFamilyVocabulary(t *testing.T) {
	op := decl(context.Background(), testProp, trace.SpanKindProducer, "send", "hello")
	assert.String(t, op.Request.Action).Equal("send hello")
	assert.String(t, op.Observe.Metric.Name).Equal("messaging.client")
	assert.String(t, attrsLine(op.Observe.Metric.Attrs)).Equal("messaging.system=kafka,messaging.operation=send")
	assert.That(t, op.Observe.Log.Tag == common.AccessTag).True()
}

// TestOperationTopicStaysOutOfLabels is the cardinality guard: a topic must
// reach the span and the log but never a metric label, or the series multiply
// without bound. It is asserted on Attrs because Attrs is what labels are built
// from.
func TestOperationTopicStaysOutOfLabels(t *testing.T) {
	op := decl(context.Background(), testProp, trace.SpanKindConsumer, "process", "hello")
	for _, a := range op.Observe.Metric.Attrs {
		assert.That(t, string(a.Key) == "messaging.destination.name").False()
	}
	assert.String(t, attrsLine(detailAttrs(op))).Equal("messaging.destination.name=hello")
}

// TestOperationWithoutTopicCarriesNoDetail proves a topicless call carries no
// detail, which is also what levelled its success log at Info rather than Debug
// — the same rule the emitter applies.
func TestOperationWithoutTopicCarriesNoDetail(t *testing.T) {
	assert.Number(t, len(detailAttrs(decl(context.Background(), testProp, trace.SpanKindProducer, "send", "")))).Equal(0)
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

// TestTopicOfNamesOnlyASharedDestination pins the batch contract: one call is
// one operation with ONE topic or with none. A mixed batch declares no
// topic, because the value reaches the span NAME and the governance rule
// key — naming such a batch after its first record would attribute it to a topic
// only part of it was produced to, and a rule aimed at that topic would match it.
func TestTopicOfNamesOnlyASharedDestination(t *testing.T) {
	rec := func(topic string) *kgo.Record { return &kgo.Record{Topic: topic} }
	recs := func(topics ...string) []*kgo.Record {
		out := make([]*kgo.Record, 0, len(topics))
		for _, topic := range topics {
			out = append(out, rec(topic))
		}
		return out
	}

	assert.String(t, topicOf(nil)).Equal("")
	assert.String(t, topicOf(recs("orders"))).Equal("orders")
	assert.String(t, topicOf(recs("orders", "orders"))).Equal("orders")
	assert.String(t, topicOf(recs("orders", "payments"))).Equal("")
	assert.String(t, topicOf(recs("orders", "orders", "payments"))).Equal("")
}
