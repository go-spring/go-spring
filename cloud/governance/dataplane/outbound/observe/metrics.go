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
	"sync"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics receives the outbound call's METRIC events. It is the seam for the
// metric plane only: the call span and the access log are the STANDARD
// capabilities (OTel / the log package) and stay in the emitters. A nil Metrics
// disables the metrics.
type Metrics interface {
	// Inflight moves the in-flight call gauge by delta: +1 when a call starts,
	// -1 when it finishes.
	Inflight(ctx context.Context, c Call, delta int64)

	// Call records one finished call: the status-classified call counter and
	// the call-level duration histogram.
	Call(ctx context.Context, c Call, status string, errorType chain.ErrorType, d time.Duration)

	// Attempt records one downstream attempt (one round of the retry loop).
	Attempt(ctx context.Context, c Call, status string, errorType chain.ErrorType, d time.Duration)

	// Fault records one fired round of a fault rule.
	Fault(ctx context.Context, c Call, f Fault)
}

// Call is one outbound call as the metric seam reports it.
type Call struct {
	// System is the client's backend name ("redis", "kafka", ...).
	System string
	// Target is what the call went TO: the operation's own target when it
	// declared one, else the label the emitter was built for. It is the
	// "service" label on every metric signal, matching the span's peer.service
	// and the access log's service field.
	Target string
	// Operation is the operation's metric prefix; "" means the client declared
	// no per-operation metrics.
	Operation string
	// Attrs are the bounded labels the record carries.
	Attrs []attribute.KeyValue
}

// Fault is one fired round of a fault rule, as the metric seam reports it.
type Fault struct {
	// Kind is the effect's vocabulary word; Class is its failure class; Status
	// is the protocol status the rule declared (0 when none).
	Kind, Class string
	Status      int
	// Rule names the rule that fired, and Attempt is the round it fired in.
	Rule    string
	Attempt int
	// Inject is whether the round's error was injected (vs a delay only); Delay
	// is the latency the rule added.
	Inject bool
	Delay  time.Duration
}

// NewOTelMetrics resolves the outbound instruments and returns the default
// OTel-backed [Metrics]. It is registered as the process's default bean.
func NewOTelMetrics() (Metrics, error) {
	ins, err := buildClientInstruments()
	if err != nil {
		return nil, err
	}
	return &otelMetrics{client: ins, ops: map[string]*opInstrumentSet{}}, nil
}

// otelMetrics is the default [Metrics].
type otelMetrics struct {
	client *clientInstrumentSet

	// ops memoizes one [opInstrumentSet] per metric prefix, owned by this Metrics
	// bean like client so a later construction resolves fresh instruments.
	mu  sync.Mutex
	ops map[string]*opInstrumentSet
}

// operationInstruments returns the instrument set for a metric prefix, building
// it on first use. It holds no per-call state — the system/service/operation
// labels travel with each record.
func (o *otelMetrics) operationInstruments(prefix string) *opInstrumentSet {
	o.mu.Lock()
	defer o.mu.Unlock()
	if s, ok := o.ops[prefix]; ok {
		return s
	}
	s := buildOpInstrumentSet(prefix)
	o.ops[prefix] = s
	return s
}

// Inflight implements [Metrics].
func (o *otelMetrics) Inflight(ctx context.Context, c Call, delta int64) {
	o.operationInstruments(c.Operation).active.Add(ctx, delta,
		metric.WithAttributes(callLabels(c.Target, c.Attrs, "", "")...))
}

// Call implements [Metrics].
func (o *otelMetrics) Call(ctx context.Context, c Call, status string, errorType chain.ErrorType, d time.Duration) {
	calls := []attribute.KeyValue{
		attribute.String("system", c.System),
		attribute.String("service", c.Target),
		attribute.String("status", status),
	}
	if errorType != "" {
		calls = append(calls, attribute.String("resilience.error_type", string(errorType)))
	}
	o.client.calls.Add(ctx, 1, metric.WithAttributes(calls...))
	o.operationInstruments(c.Operation).duration.Record(ctx, d.Seconds(),
		metric.WithAttributes(callLabels(c.Target, c.Attrs, status, errorType)...))
}

// Attempt implements [Metrics].
func (o *otelMetrics) Attempt(ctx context.Context, c Call, status string, errorType chain.ErrorType, d time.Duration) {
	o.operationInstruments(c.Operation).attempts.Record(ctx, d.Seconds(),
		metric.WithAttributes(callLabels(c.Target, c.Attrs, status, errorType)...))
}

// Fault implements [Metrics].
func (o *otelMetrics) Fault(ctx context.Context, c Call, f Fault) {
	base := []attribute.KeyValue{
		attribute.String("system", c.System),
		attribute.String("service", c.Target),
		attribute.String("rule", f.Rule),
		attribute.Int("attempt", f.Attempt),
	}
	if f.Inject {
		labels := append(append([]attribute.KeyValue{}, base...),
			attribute.String("kind", f.Kind),
			attribute.String("class", f.Class))
		if f.Status > 0 {
			labels = append(labels, attribute.Int("status", f.Status))
		}
		o.client.faultInjected.Add(ctx, 1, metric.WithAttributes(labels...))
	}
	if f.Delay > 0 {
		o.client.faultDelayed.Add(ctx, 1, metric.WithAttributes(base...))
	}
}

// callLabels builds the metric labels for a call: the operation's bounded attrs,
// the target label, and — where the metric is outcome-classified — the status.
//
// The service label is what keeps two instances of one backend (two redis
// pools, two mysql instances) from collapsing into a single series: the
// operation's own attrs cannot express it. Detail is never included, so a key or
// a statement can never become a label.
//
// The slice is fresh: attrs comes off the context and is shared, so appending in
// place could write into a sibling call's array.
func callLabels(service string, attrs []attribute.KeyValue, status string, errorType chain.ErrorType) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(attrs)+3)
	out = append(out, attrs...)
	out = append(out, attribute.String("service", service))
	if errorType != "" {
		out = append(out, attribute.String("resilience.error_type", string(errorType)))
	}
	if status == "" {
		return out
	}
	return append(out, attribute.String("status", status))
}
