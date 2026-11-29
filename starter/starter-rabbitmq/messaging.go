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

// messaging.go holds every conversion between the broker-neutral
// [messaging.Message] and AMQP: the envelope <-> amqp.Publishing/Delivery
// mapping and the W3C trace context carried in the message headers. The
// direction beans live in publisher.go and consumer.go.

package StarterRabbitMQ

import (
	"context"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/propagate"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// headerMsgKey carries the envelope's ordering key across AMQP: AMQP has no
// per-message key concept, so the driver round-trips msg.Key through a reserved
// header and restores it on consume. The AMQP MessageId is NOT used for it — it
// carries the envelope's unique message id instead (see publishingFor).
const headerMsgKey = "x-msg-key"

// toAMQPTable converts envelope headers into an amqp.Table, returning nil for an
// empty map.
func toAMQPTable(h map[string]string) amqp.Table {
	if len(h) == 0 {
		return nil
	}
	t := make(amqp.Table, len(h))
	for k, v := range h {
		t[k] = v
	}
	return t
}

// publishingFor builds the AMQP message for an envelope.
func publishingFor(msg *messaging.Message) amqp.Publishing {
	headers := toAMQPTable(msg.Headers)
	if msg.Key != "" {
		if headers == nil {
			headers = amqp.Table{}
		}
		headers[headerMsgKey] = msg.Key
	}
	return amqp.Publishing{
		Body:      msg.Payload,
		Headers:   headers,
		MessageId: msg.Header(messaging.HeaderMessageID),
	}
}

// fromDelivery builds a messaging.Message from a received amqp.Delivery,
// flattening the string-valued headers into the envelope form and lifting the
// reserved key header back into Message.Key.
func fromDelivery(d *amqp.Delivery) *messaging.Message {
	var headers map[string]string
	if len(d.Headers) > 0 {
		headers = make(map[string]string, len(d.Headers))
		for k, v := range d.Headers {
			if s, ok := v.(string); ok {
				headers[k] = s
			}
		}
	}
	m := &messaging.Message{
		Payload:   d.Body,
		Headers:   headers,
		Timestamp: d.Timestamp,
	}
	if key, ok := headers[headerMsgKey]; ok {
		m.Key = key
		delete(headers, headerMsgKey)
	}
	return m
}

// tableCarrier adapts an AMQP table to [propagate.Carrier]: only string
// values read — non-string table entries are not the marker's shape. A view:
// Set writes through.
type tableCarrier amqp.Table

var _ propagate.Carrier = tableCarrier(nil)

// Keys returns the table's keys, in no particular order.
func (t tableCarrier) Keys() []string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	return keys
}

// Values returns the string value stored under key, nil otherwise.
func (t tableCarrier) Values(key string) []string {
	if v, ok := t[key].(string); ok && v != "" {
		return []string{v}
	}
	return nil
}

// Set stores value under key as a string, replacing.
func (t tableCarrier) Set(key, value string) {
	t[key] = value
}

// injectW3C inserts the current trace context into pub.Headers so the receiver
// can continue the trace across the broker. With no valid span on ctx it writes
// nothing.
func injectW3C(ctx context.Context, pub *amqp.Publishing) {
	if pub.Headers == nil {
		pub.Headers = amqp.Table{}
	}
	otel.GetTextMapPropagator().Inject(ctx, publishingCarrier{pub})
}

// extractW3C pulls the upstream trace context out of d.Headers. Returns the
// input ctx unchanged when no context was propagated.
func extractW3C(ctx context.Context, d *amqp.Delivery) context.Context {
	if len(d.Headers) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, deliveryCarrier{d})
}

// publishingCarrier adapts an amqp.Publishing's Headers table to the OTel
// TextMapCarrier interface for context injection.
type publishingCarrier struct{ pub *amqp.Publishing }

func (c publishingCarrier) Get(key string) string {
	if v, ok := c.pub.Headers[key].(string); ok {
		return v
	}
	return ""
}

func (c publishingCarrier) Set(key, value string) {
	c.pub.Headers[key] = value
}

func (c publishingCarrier) Keys() []string {
	keys := make([]string, 0, len(c.pub.Headers))
	for k := range c.pub.Headers {
		keys = append(keys, k)
	}
	return keys
}

// deliveryCarrier adapts an amqp.Delivery's Headers table to the OTel
// TextMapCarrier interface for context extraction. Extraction never mutates the
// delivery, so Set is a no-op.
type deliveryCarrier struct{ d *amqp.Delivery }

func (c deliveryCarrier) Get(key string) string {
	if v, ok := c.d.Headers[key].(string); ok {
		return v
	}
	return ""
}

func (c deliveryCarrier) Set(string, string) {}

func (c deliveryCarrier) Keys() []string {
	keys := make([]string, 0, len(c.d.Headers))
	for k := range c.d.Headers {
		keys = append(keys, k)
	}
	return keys
}

var _ propagation.TextMapCarrier = publishingCarrier{}
var _ propagation.TextMapCarrier = deliveryCarrier{}
