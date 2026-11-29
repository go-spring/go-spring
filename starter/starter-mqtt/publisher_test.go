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

package StarterMQTT

import (
	"context"
	"strings"
	"testing"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// operation is the starter's whole declaration: the bounded attributes become
// metric labels, so they must carry only the family vocabulary; the topic rides
// in Detail (span + log only), and the access tag rides along.
func TestOperationDeclaresBoundedAttrsAndTopicDetail(t *testing.T) {
	op := chain.MessagingOp(context.Background(), testProp, trace.SpanKindProducer, mqttSystem, "send", "sensors/temp")
	op.Observe.Log.Tag = accessTag

	assert.That(t, op.Request.Action).Equal("send sensors/temp")
	assert.That(t, op.Observe.Metric.Name).Equal("messaging.client")
	assert.That(t, op.Observe.Log.Tag).Equal(accessTag)

	keys := make([]string, 0, len(op.Observe.Metric.Attrs))
	for _, a := range op.Observe.Metric.Attrs {
		keys = append(keys, string(a.Key))
	}
	assert.That(t, keys).Equal([]string{"messaging.system", "messaging.operation"})

	assert.That(t, len(detailAttrs(op))).Equal(1)
	assert.That(t, string(detailAttrs(op)[0].Key)).Equal("messaging.destination.name")
	assert.That(t, detailAttrs(op)[0].Value.AsString()).Equal("sensors/temp")
}

// A topicless call carries no detail at all, which is also what levelled its
// success log at Info rather than Debug.
func TestOperationOmitsDetailWithoutTopic(t *testing.T) {
	op := chain.MessagingOp(context.Background(), testProp, trace.SpanKindConsumer, mqttSystem, "process", "")
	op.Observe.Log.Tag = accessTag
	assert.That(t, len(detailAttrs(op))).Equal(0)
}

// The topic in Detail is bounded — a topic can be arbitrarily long and a span or
// a log line has no use for all of it.
func TestOperationTruncatesTopic(t *testing.T) {
	op := chain.MessagingOp(context.Background(), testProp, trace.SpanKindProducer, mqttSystem, "send", strings.Repeat("a", 512+64))
	op.Observe.Log.Tag = accessTag
	assert.That(t, len(detailAttrs(op)[0].Value.AsString())).Equal(512)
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

func TestOperationVocabulary(t *testing.T) {
	pub := chain.MessagingOp(context.Background(), testProp, trace.SpanKindProducer, mqttSystem, "send", "sensors/temp")
	pub.Observe.Log.Tag = accessTag
	assert.That(t, pub.Request.Action).Equal("send sensors/temp")
	assert.That(t, pub.Observe.Metric.Name).Equal("messaging.client")
	assert.That(t, pub.Observe.Log.Tag).Equal(accessTag)

	con := chain.MessagingOp(context.Background(), testProp, trace.SpanKindConsumer, mqttSystem, "process", "sensors/temp")
	con.Observe.Log.Tag = accessTag
	assert.That(t, con.Request.Action).Equal("process sensors/temp")
	assert.That(t, con.Observe.Metric.Name).Equal("messaging.client")
}
