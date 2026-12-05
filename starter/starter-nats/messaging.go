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
// [messaging.Message] and NATS: the envelope <-> nats.Msg mapping and the W3C
// trace context carried in the message headers. The direction beans themselves
// live in publisher.go and consumer.go.

package StarterNATS

import (
	"context"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/messaging"
	"go.opentelemetry.io/otel/propagation"
)

// headerMsgKey carries the envelope's ordering key across NATS: core NATS
// subjects have no key concept, so the driver round-trips msg.Key through a
// reserved message header and restores it on consume.
const headerMsgKey = "x-msg-key"

// toNatsHeader converts the envelope headers into a nats.Header. It returns nil
// for an empty map so a plain Publish path is unaffected.
func toNatsHeader(h map[string]string) nats.Header {
	if len(h) == 0 {
		return nil
	}
	nh := make(nats.Header, len(h))
	for k, v := range h {
		nh.Set(k, v)
	}
	return nh
}

// toNatsMsg encodes an envelope into a nats.Msg. NATS has no key concept, so the
// ordering key rides a reserved header; the consumer lifts it back.
func toNatsMsg(topic string, msg *messaging.Message) *nats.Msg {
	nm := &nats.Msg{Subject: topic, Data: msg.Payload, Header: toNatsHeader(msg.Headers)}
	if msg.Key != "" {
		if nm.Header == nil {
			nm.Header = nats.Header{}
		}
		nm.Header.Set(headerMsgKey, msg.Key)
	}
	return nm
}

// fromNatsMsg builds a messaging.Message from a received nats.Msg. The envelope
// header form is single-valued, so a multi-valued NATS header keeps only its
// first value; the transport-internal x-msg-key header is lifted into Message.Key
// rather than exposed as an application header.
func fromNatsMsg(nm *nats.Msg) *messaging.Message {
	var headers map[string]string
	if len(nm.Header) > 0 {
		headers = make(map[string]string, len(nm.Header))
		for k := range nm.Header {
			headers[k] = nm.Header.Get(k)
		}
	}
	key := nm.Header.Get(headerMsgKey)
	delete(headers, headerMsgKey)
	return &messaging.Message{Key: key, Payload: nm.Data, Headers: headers}
}

// injectW3C inserts the current trace context into msg.Header so the receiver
// can continue the trace across the broker. With no valid span on ctx it
// writes nothing.
func injectW3C(ctx context.Context, msg *nats.Msg) {
	if msg.Header == nil {
		msg.Header = nats.Header{}
	}
	propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(msg.Header))
}

// extractW3C pulls the upstream trace context out of msg.Header. Returns the
// input ctx unchanged when no context was propagated.
func extractW3C(ctx context.Context, msg *nats.Msg) context.Context {
	if len(msg.Header) == 0 {
		return ctx
	}
	return propagation.TraceContext{}.Extract(ctx, propagation.HeaderCarrier(msg.Header))
}
