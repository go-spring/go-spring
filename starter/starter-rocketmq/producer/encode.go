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

// encode.go holds the outbound side's RocketMQ encoding: the W3C trace context
// carried in the message user properties.

package StarterRocketMQProducer

import (
	"context"

	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// rocketmq-client-go has no OTel contrib and no span injection point of its
// own. Message-level tracing is internal: the declaration seam injects the
// W3C trace context into the message's user properties (delivered verbatim to
// consumers), and the resilience layer emits the producer/consumer spans, so
// the two edges link across services the same way HTTP/Kafka paths do.

// injectTraceContext inserts the current W3C trace context into msg's user
// properties, so a subscriber can continue the trace across the broker. It is
// called inside the declare seam with the attempt ctx the executor hands inward,
// so the traceparent carries the executor's span. With no valid span on ctx it
// writes nothing meaningful.
func injectTraceContext(ctx context.Context, msg *primitive.Message) {
	otel.GetTextMapPropagator().Inject(ctx, msgCarrier{msg})
}

// msgCarrier adapts a primitive.Message to the OTel TextMapCarrier interface
// so W3C context can be injected into the message user properties, mirroring
// the kafka starter's common.RecordCarrier.
type msgCarrier struct {
	msg *primitive.Message
}

var _ propagation.TextMapCarrier = msgCarrier{}

// Get returns the value of the user property with key.
func (c msgCarrier) Get(key string) string { return c.msg.GetProperty(key) }

// Set writes the user property key=value.
func (c msgCarrier) Set(key, value string) { c.msg.WithProperty(key, value) }

// Keys enumerates the user property names.
func (c msgCarrier) Keys() []string {
	m := c.msg.GetProperties()
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
