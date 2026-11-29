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
// [messaging.Message] and Pulsar: the envelope mapping and the W3C trace
// context carried in the message properties. The direction beans live in
// publisher.go and consumer.go.

package StarterPulsar

import (
	"context"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/messaging"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// fromPulsarMsg builds a messaging.Message from a received pulsar.Message.
func fromPulsarMsg(msg pulsar.Message) *messaging.Message {
	return &messaging.Message{
		Key:       msg.Key(),
		Payload:   msg.Payload(),
		Headers:   msg.Properties(),
		Timestamp: msg.PublishTime(),
	}
}

// injectTraceContext inserts the current W3C trace context into
// msg.Properties, so a subscriber can continue the trace across the broker.
// With no valid span on ctx it writes nothing meaningful.
func injectTraceContext(ctx context.Context, msg *pulsar.ProducerMessage) {
	if msg.Properties == nil {
		msg.Properties = make(map[string]string)
	}
	otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(msg.Properties))
}

// extractTraceContext pulls the upstream trace context out of props. It returns
// the input ctx unchanged when nothing was propagated.
func extractTraceContext(ctx context.Context, props map[string]string) context.Context {
	if len(props) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(props))
}
