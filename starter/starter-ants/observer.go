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

// observer.go is ants' observability seam: the per-submit and per-instance
// metrics this starter reports, and the default OTel-backed adapter.
//
// ants is an in-process goroutine pool with no external dependency, so it does
// not route through the resilience executor chain and emits no per-submit span
// or access log. It emits its own metrics through Observer instead.

package StarterAnts

import (
	"context"
	"errors"

	"github.com/panjf2000/ants/v2"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// componentName is the instrumentation scope name every meter in this package
// reports under.
const componentName = "go-spring.org/starter-ants"

// Status values carried on ants.submit.total.
const (
	statusOK       = "ok"
	statusOverload = "overload"
	statusClosed   = "closed"
	statusError    = "error"
)

// Stats is one pool instance's point-in-time state, read once per metric
// collection.
type Stats struct {
	Cap     int64
	Running int64
	Free    int64
	Waiting int64
}

// Observer receives ants' observability events. A nil Observer disables
// observation; implementations must not block.
type Observer interface {
	// Submit records one Pool.Submit outcome. instance names the pool and
	// status is ok|overload|closed|error.
	Submit(instance, status string)

	// ObserveStats registers read as the source of one pool's state gauges,
	// labelled with instance. The returned off removes it; after off the
	// reader is never called again.
	ObserveStats(instance string, read func() Stats) (off func(), err error)
}

// submitStatus maps a Pool.Submit error onto the bounded status label.
func submitStatus(err error) string {
	switch {
	case err == nil:
		return statusOK
	case errors.Is(err, ants.ErrPoolOverload):
		return statusOverload
	case errors.Is(err, ants.ErrPoolClosed):
		return statusClosed
	default:
		return statusError
	}
}

// statInstrument describes one observable gauge registered per pool.
type statInstrument struct {
	name string
	desc string
	read func(Stats) int64
}

var statInstruments = []statInstrument{
	{name: "ants.pool.cap", desc: "Configured worker capacity of the pool (-1 if unbounded)", read: func(s Stats) int64 { return s.Cap }},
	{name: "ants.pool.running", desc: "Number of currently executing workers", read: func(s Stats) int64 { return s.Running }},
	{name: "ants.pool.free", desc: "Number of idle workers available (-1 if unbounded)", read: func(s Stats) int64 { return s.Free }},
	{name: "ants.pool.waiting", desc: "Number of tasks blocked waiting for a worker", read: func(s Stats) int64 { return s.Waiting }},
}

// NewOTelObserver resolves the package's OTel instruments and returns the
// default OTel-backed [Observer].
func NewOTelObserver() (Observer, error) {
	m := otel.Meter(componentName)
	o := &otelObserver{
		meter:  m,
		gauges: make([]metric.Int64ObservableGauge, len(statInstruments)),
	}

	for i, inst := range statInstruments {
		g, err := m.Int64ObservableGauge(inst.name,
			metric.WithDescription(inst.desc),
			metric.WithUnit("{worker}"))
		if err != nil {
			return nil, errutil.Explain(err, "ants: create gauge %q", inst.name)
		}
		o.gauges[i] = g
	}

	submits, err := m.Int64Counter("ants.submit.total",
		metric.WithDescription("Pool task submissions, by instance and status"),
		metric.WithUnit("{task}"))
	if err != nil {
		return nil, errutil.Explain(err, "ants: create counter %q", "ants.submit.total")
	}
	o.submits = submits
	return o, nil
}

type otelObserver struct {
	meter   metric.Meter
	gauges  []metric.Int64ObservableGauge
	submits metric.Int64Counter
}

func (o *otelObserver) Submit(instance, status string) {
	o.submits.Add(context.Background(), 1, metric.WithAttributes(
		attribute.String("instance", instance),
		attribute.String("status", status),
	))
}

// ObserveStats registers a per-pool callback on the shared gauges rather than
// attaching a creation-time callback (which the OTel SDK drops on subsequent
// creations of the same instrument descriptor).
func (o *otelObserver) ObserveStats(instance string, read func() Stats) (func(), error) {
	attrs := metric.WithAttributes(attribute.String("instance", instance))
	insts := make([]metric.Observable, len(o.gauges))
	for i, g := range o.gauges {
		insts[i] = g
	}
	reg, err := o.meter.RegisterCallback(func(_ context.Context, ob metric.Observer) error {
		snap := read()
		for i, inst := range statInstruments {
			ob.ObserveInt64(o.gauges[i], inst.read(snap), attrs)
		}
		return nil
	}, insts...)
	if err != nil {
		return nil, err
	}
	return func() { _ = reg.Unregister() }, nil
}
