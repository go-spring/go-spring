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

// Package connstate owns the messaging family's connection-state signal: the
// `messaging.client.connection.state_changes` counter and the log fields that
// pair with it. Every broker starter reports the same metric under the same
// keys; only the state vocabulary (connected/lost/reconnecting, closed/blocked,
// ...) is the driver's own.
//
// The signal is driven by the client SDK's connection callbacks, not by a call,
// so it cannot ride the operation emitter the rest of the family uses.
package connstate

import (
	"context"

	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// metricName is the family-wide counter name.
const metricName = "messaging.client.connection.state_changes"

// Observer receives connection-state transitions. A nil Observer disables the
// counter; implementations must not block.
type Observer interface {
	// ConnectionStateChanged records one connection-state transition.
	ConnectionStateChanged(ctx context.Context, state string)
}

// OTelObserver is the default [Observer]: one counter registered under the
// starter's component scope, labelled by broker system and state.
type OTelObserver struct {
	changes metric.Int64Counter
	system  string
}

// NewOTelObserver resolves the counter under component and returns the default
// [Observer] labelling every event with system.
func NewOTelObserver(component, system string) (*OTelObserver, error) {
	changes, err := otel.Meter(component).Int64Counter(metricName,
		metric.WithDescription("Connection-state transitions reported by the messaging client"),
		metric.WithUnit("{event}"))
	if err != nil {
		return nil, errutil.Explain(err, "messaging: register "+metricName)
	}
	return &OTelObserver{changes: changes, system: system}, nil
}

// ConnectionStateChanged implements [Observer].
func (o *OTelObserver) ConnectionStateChanged(ctx context.Context, state string) {
	o.changes.Add(ctx, 1, metric.WithAttributes(
		attribute.String("messaging.system", o.system),
		attribute.String("state", state),
	))
}

// Counter counts one transition and returns the fields its log line carries.
// Returning them together is what keeps the metric's attribute and the log's key
// from being spelled twice — a drifted key is silent: the line still looks
// right and joins nothing.
type Counter struct {
	system string
	obs    Observer
}

// NewCounter builds a Counter for system; a nil obs disables the metric.
func NewCounter(system string, obs Observer) *Counter {
	return &Counter{system: system, obs: obs}
}

// Record counts one transition and returns the fields its log line carries.
func (c *Counter) Record(ctx context.Context, state string) []log.Field {
	if c.obs != nil {
		c.obs.ConnectionStateChanged(ctx, state)
	}
	return []log.Field{
		log.String("messaging.system", c.system),
		log.String("state", state),
	}
}
