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

package observe

import (
	"context"

	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/strutil"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// maxDetail bounds a value captured as an open-set detail attribute, matching
// the outbound chain's rule: a destination is span/log material, never a label.
const maxDetail = 512

// metricMessagingServer is the request-plane family a consumed message declares.
const metricMessagingServer = "messaging.server"

// ServerOperation is the declaration of one inbound request's signals: what the
// adapter knows before the handler runs. It is the server-side counterpart of
// the client's operation description, without the client-only vocabulary —
// there is no retry declaration here; the span Kind defaults to Server and a
// message consumer overrides it to Consumer (see [MessagingServerOp]).
type ServerOperation struct {
	// Action is the interface being invoked, in the protocol's own format
	// ("GET /users/{id}", "/pkg.Svc/Method"). It names the span and is the
	// access log's identity.
	Action string

	// Metadata is the request's targeting set, read by admission's rule
	// matching and never emitted. [NewServerOperation] records the standard
	// context-derived dimensions (the traffic class under "traffic"); a
	// middleware adds its own dimensions on the returned value. It carries only
	// rule-addressable dimensions, never payload or high-cardinality ids.
	Metadata map[string]string

	// Observe is the signal declaration. It is DECLARATION ONLY; the response
	// half is recorded through [Observation.Response].
	Observe ServerObserve
}

// NewServerOperation is the base constructor every inbound middleware starts
// from: the standard dimensions the request's context carries are recorded at
// construction, so no middleware can forget them. Today that is the traffic
// class, written as the ordinary metadata key "traffic" — a rule targets it with
// match.traffic.exact=loadtest (or =real) exactly like any other dimension.
//
// The caller fills the rest of the declaration (the signal groups in
// [ServerOperation.Observe]) on the returned value.
func NewServerOperation(ctx context.Context, prop traffic.Propagator, action string) ServerOperation {
	return ServerOperation{
		Action: action,
		Metadata: map[string]string{
			"traffic": prop.Kind(ctx).Label(),
		},
	}
}

// MessagingServerOp is the server-side operation a CONSUMED message is: the
// operation word ("process"), the system it came from and the destination it
// was delivered on. It is the inbound counterpart of the outbound chain's
// MessagingOp, so a consume's span pairs with its producer edge when the span
// kind is Consumer.
func MessagingServerOp(ctx context.Context, prop traffic.Propagator, system, operation, destination string) ServerOperation {
	op := NewServerOperation(ctx, prop, operation)
	attrs := []attribute.KeyValue{
		attribute.String("messaging.system", system),
		attribute.String("messaging.operation", operation),
	}
	fields := []log.Field{
		log.String("messaging.system", system),
		log.String("messaging.operation", operation),
	}
	if destination != "" {
		dest := strutil.Truncate(destination, maxDetail)
		attrs = append(attrs, attribute.String("messaging.destination.name", dest))
		fields = append(fields, log.String("messaging.destination.name", dest))
		op.Action = operation + " " + destination
	}
	op.Observe = ServerObserve{
		Metric: ServerMetric{
			Name: metricMessagingServer,
			Attrs: []attribute.KeyValue{
				attribute.String("messaging.system", system),
				attribute.String("messaging.operation", operation),
			},
		},
		Span: ServerSpan{Kind: trace.SpanKindConsumer, Attrs: attrs},
		Log:  ServerLog{QuietSuccess: true, Fields: fields},
	}
	return op
}

// ServerObserve groups the server's signal declarations by signal type.
type ServerObserve struct {
	Log    ServerLog
	Span   ServerSpan
	Metric ServerMetric
}

// ServerLog is the access-log group of a server operation.
type ServerLog struct {
	// Tag is the tag the access log is written under.
	Tag *log.Tag

	// QuietSuccess levels a successful request's access line at Debug.
	QuietSuccess bool

	// Fields are the request-half access-log fields, verbatim.
	Fields []log.Field
}

// ServerSpan is the trace group of a server operation.
type ServerSpan struct {
	// Kind is the span's edge. Zero means [trace.SpanKindServer], the inbound
	// default; a message consumer states [trace.SpanKindConsumer] so the trace
	// UI pairs it with the producer edge.
	Kind trace.SpanKind

	// Attrs are the span attributes.
	Attrs []attribute.KeyValue

	// Links are the trace links this request adds (a consumer edge's producer).
	Links []trace.Link
}

// ServerMetric is the metric group of a server operation.
type ServerMetric struct {
	// Name is the metric family prefix ("http.server"). It is required unless
	// Disabled says another layer already owns the family.
	Name string

	// Attrs are the bounded metric labels.
	Attrs []attribute.KeyValue

	// Disabled states that this route's request-plane family metrics are emitted
	// by the protocol's own instrumentation, so this layer must not emit them
	// again. The always-on resilience.server.* signals are still emitted: they
	// are this layer's own, not the family's. It is the explicit form of "this
	// route needs no declared metrics", replacing the old zero-value shorthand.
	Disabled bool
}
