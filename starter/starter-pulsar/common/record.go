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

// record.go holds what both directions share about a message: the
// broker-neutral [messaging.Message] <-> Pulsar mapping, the W3C trace context
// carried in the message properties, and the identity values (system name,
// access tag, service label) they declare. The direction beans themselves live
// in producer and consumer.

package common

import (
	"context"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/stdlib/netutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// System is the messaging.system value every operation declares.
const System = "pulsar"

// AccessTag is the log tag the access lines of both directions carry.
var AccessTag = log.RegisterAppTag("pulsar", "access")

// ServiceLabel fixes the governance label a server URL scopes limiter/breaker
// state by, falling back to the redacted URL.
func ServiceLabel(url string) string {
	return label.ServiceLabel("pulsar", netutil.RedactURL(url))
}

// FromPulsarMsg builds a messaging.Message from a received pulsar.Message.
func FromPulsarMsg(msg pulsar.Message) *messaging.Message {
	return &messaging.Message{
		Key:       msg.Key(),
		Payload:   msg.Payload(),
		Headers:   msg.Properties(),
		Timestamp: msg.PublishTime(),
	}
}

// InjectTraceContext inserts the current W3C trace context into
// msg.Properties, so a subscriber can continue the trace across the broker.
// With no valid span on ctx it writes nothing meaningful.
func InjectTraceContext(ctx context.Context, msg *pulsar.ProducerMessage) {
	if msg.Properties == nil {
		msg.Properties = make(map[string]string)
	}
	otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(msg.Properties))
}

// ExtractTraceContext pulls the upstream trace context out of props. It returns
// the input ctx unchanged when nothing was propagated.
func ExtractTraceContext(ctx context.Context, props map[string]string) context.Context {
	if len(props) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(props))
}
