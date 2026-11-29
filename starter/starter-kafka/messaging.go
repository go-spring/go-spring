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

// messaging.go holds the envelope/record conversion both directions share: the
// broker-neutral [messaging.Message] <-> franz-go record mapping, and the
// record-header carrier that trace context and the load-test marker ride on.
// The direction beans themselves live in publisher.go and consumer.go.

package StarterKafka

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/propagate"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// toRecordHeaders converts envelope headers into kgo record headers, returning
// nil for an empty map.
func toRecordHeaders(h map[string]string) []kgo.RecordHeader {
	if len(h) == 0 {
		return nil
	}
	hs := make([]kgo.RecordHeader, 0, len(h))
	for k, v := range h {
		hs = append(hs, kgo.RecordHeader{Key: k, Value: []byte(v)})
	}
	return hs
}

// toRecord encodes an envelope into a kgo record and injects the current trace
// context into its headers, so the consumer can continue the trace.
func toRecord(ctx context.Context, topic string, msg *messaging.Message) *kgo.Record {
	rec := &kgo.Record{Topic: topic, Value: msg.Payload, Headers: toRecordHeaders(msg.Headers)}
	if msg.Key != "" {
		rec.Key = []byte(msg.Key)
	}
	otel.GetTextMapPropagator().Inject(ctx, recordCarrier{rec})
	return rec
}

// fromRecord builds a messaging.Message from a consumed kgo record.
func fromRecord(rec *kgo.Record) *messaging.Message {
	var headers map[string]string
	if len(rec.Headers) > 0 {
		headers = make(map[string]string, len(rec.Headers))
		for _, h := range rec.Headers {
			headers[h.Key] = string(h.Value)
		}
	}
	return &messaging.Message{
		Key:       string(rec.Key),
		Payload:   rec.Value,
		Headers:   headers,
		Timestamp: rec.Timestamp,
	}
}

// recordCarrier adapts a kgo.Record's headers to the OTel TextMapCarrier
// interface for trace-context injection (publish) and extraction (consume),
// and to propagate.Carrier for the load-test marker.
type recordCarrier struct{ rec *kgo.Record }

var _ propagate.Carrier = recordCarrier{}

func (c recordCarrier) Get(key string) string {
	for _, h := range c.rec.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

// Values returns the single value Get finds, nil when absent or empty.
func (c recordCarrier) Values(key string) []string {
	if v := c.Get(key); v != "" {
		return []string{v}
	}
	return nil
}

func (c recordCarrier) Set(key, value string) {
	for i := range c.rec.Headers {
		if c.rec.Headers[i].Key == key {
			c.rec.Headers[i].Value = []byte(value)
			return
		}
	}
	c.rec.Headers = append(c.rec.Headers, kgo.RecordHeader{Key: key, Value: []byte(value)})
}

func (c recordCarrier) Keys() []string {
	keys := make([]string, 0, len(c.rec.Headers))
	for _, h := range c.rec.Headers {
		keys = append(keys, h.Key)
	}
	return keys
}

var _ propagation.TextMapCarrier = recordCarrier{}

// serviceLabelOf fixes the governance label a broker list scopes
// limiter/breaker state by.
func serviceLabelOf(brokers string) string {
	return label.ServiceLabel("kafka", brokers)
}
