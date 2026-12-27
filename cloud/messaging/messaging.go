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

// Package messaging defines a framework-agnostic abstraction for
// publish/subscribe messaging, expressed in Go idioms.
//
// The abstraction has exactly two directions, modelled separately and never
// sharing a bean:
//
//   - [Publisher] is the outbound side: a client that sends a [Message] to a
//     topic chosen at call time. It is a short-lived call target, not a
//     long-running process.
//   - The inbound side is a consumer a broker starter exposes as a gs.Server:
//     it owns the subscription loop and delivers every message to the
//     application's single [Handler], tagging each delivery with the topic it
//     came from. The consumer's lifecycle — start, readiness, graceful drain —
//     belongs to the framework, exactly like an HTTP server; this package does
//     not model it.
//
// Brokers are wired by their starters, not here: each broker starter owns its
// own client-construction seam and builds a [Publisher] per configured outbound
// instance and a consumer server per configured inbound instance; the two
// directions are independent.
//
// Observability rides the envelope: because Headers is a plain map[string]string
// it doubles as a W3C trace-context carrier, so trace context is injected on
// publish and extracted on consume without any driver importing a tracing
// library. This package emits nothing itself: a driver declares what each
// operation is on the context, and the emitter on the call's chain reports it.
package messaging

import (
	"context"
	"time"
)

// Message is the broker-neutral envelope carried across a driver. Payload is the
// opaque body; Headers carries metadata (including propagated trace context);
// Key is the optional partitioning / ordering key that brokers with a notion of
// keyed streams (Kafka, JetStream) map onto their native key.
type Message struct {
	// Key is the optional partition/ordering key. Empty means unkeyed.
	Key string

	// Payload is the opaque message body.
	Payload []byte

	// Headers carries string metadata; it doubles as the trace-context carrier.
	// It may be nil on a freshly constructed message; use SetHeader to populate.
	Headers map[string]string

	// Timestamp is when the message was produced. Drivers set it on consume from
	// the broker's own timestamp when available; producers may leave it zero.
	Timestamp time.Time
}

// Header returns the value for key, or the empty string when absent.
func (m *Message) Header(key string) string {
	if m == nil || m.Headers == nil {
		return ""
	}
	return m.Headers[key]
}

// SetHeader sets key to value, allocating the map on first use.
func (m *Message) SetHeader(key, value string) {
	if m.Headers == nil {
		m.Headers = make(map[string]string)
	}
	m.Headers[key] = value
}

// Handler processes every consumed [Message]. One handler serves all
// subscriptions of a consumer instance; topic names the topic that delivered
// the message (subject / queue / subject, in the broker's own terms), so an
// application may dispatch on it internally. The framework deliberately imposes
// no router: topic is passed straight through and the application decides what
// to do with it.
//
// Returning a non-nil error signals the driver that delivery failed; how that
// surfaces (nack, redelivery, log) is broker-specific and documented by each
// driver.
type Handler interface {
	Handle(ctx context.Context, topic string, msg *Message) error
}

// HandlerFunc adapts a plain function to [Handler].
type HandlerFunc func(ctx context.Context, topic string, msg *Message) error

// Handle implements [Handler].
func (f HandlerFunc) Handle(ctx context.Context, topic string, msg *Message) error {
	return f(ctx, topic, msg)
}

// Publisher sends messages to a topic chosen at call time. It is obtained as a
// bean from a broker starter. Implementations must be safe for concurrent use;
// Close releases the underlying producer resources (it is not shared with the
// inbound side).
//
// topic is the high-level publish target; each driver maps it onto
// its own address concept (subject / queue / exchange).
type Publisher interface {
	// Publish sends msg to topic.
	Publish(ctx context.Context, topic string, msg *Message) error

	// Close releases resources held by this publisher.
	Close() error
}
