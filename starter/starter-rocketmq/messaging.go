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
// [messaging.Message] and RocketMQ: the envelope mapping and the W3C trace
// context carried in the message properties. The direction beans live in
// publisher.go and consumer.go.

package StarterRocketMQ

import (
	"context"
	"time"

	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/messaging"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// fromMessageExt builds a messaging.Message from a received MessageExt.
func fromMessageExt(ext *primitive.MessageExt) *messaging.Message {
	return &messaging.Message{
		Key:       ext.GetProperty(primitive.PropertyKeys),
		Payload:   ext.Body,
		Headers:   ext.GetProperties(),
		Timestamp: time.UnixMilli(ext.StoreTimestamp),
	}
}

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

// extractTraceContext pulls the upstream trace context out of props. It returns
// the input ctx unchanged when nothing was propagated. It runs before the
// consume's operation is declared, so the executor's consumer span nests under
// the producer's rather than starting a new trace root.
func extractTraceContext(ctx context.Context, props map[string]string) context.Context {
	if len(props) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(props))
}

// msgCarrier adapts a primitive.Message to the OTel TextMapCarrier interface
// so W3C context can be injected into / extracted from the message user
// properties, mirroring kafka-go's recordCarrier.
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
