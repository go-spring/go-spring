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

package gopool

import (
	"context"
	"errors"
	"sync"

	"go-spring.org/spring/gs"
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

// Observer receives the pool family's observability events. A nil Observer
// disables observation; implementations must not block.
//
// A goroutine pool is an in-process construct with no external dependency, so
// it does not route through the resilience executor chain and emits no
// per-submit span or access log. It emits its own metrics through this seam
// instead.
type Observer interface {
	// Submit records one Pool.Submit outcome. instance names the pool and
	// status is ok|overload|closed|error. ctx is the submitting call's
	// context, the one the record is attributed to.
	Submit(ctx context.Context, instance, status string)

	// ObserveStats registers read as the source of one pool's state gauges,
	// labelled with instance. The pool releases nothing: a registration is
	// replaced by a later one under the same instance, and the observer ends
	// every registration at shutdown, from its PreStop.
	ObserveStats(instance string, read func() Stats) error
}

// SubmitStatus maps a [Pool.Submit] error onto the bounded status label
// (ok|overload|closed|error) an [Observer] receives.
func SubmitStatus(err error) string {
	switch {
	case err == nil:
		return statusOK
	case errors.Is(err, ErrPoolOverload):
		return statusOverload
	case errors.Is(err, ErrPoolClosed):
		return statusClosed
	default:
		return statusError
	}
}

// statInstrument describes one observable gauge registered per pool.
type statInstrument struct {
	name string
	desc string
	read func(Stats) int
}

var statInstruments = []statInstrument{
	{name: "ants.pool.cap", desc: "Configured worker capacity of the pool (-1 if unbounded)", read: func(s Stats) int { return s.Cap }},
	{name: "ants.pool.running", desc: "Number of currently executing workers", read: func(s Stats) int { return s.Running }},
	{name: "ants.pool.free", desc: "Number of idle workers available (-1 if unbounded)", read: func(s Stats) int { return s.Free }},
	{name: "ants.pool.waiting", desc: "Number of tasks blocked waiting for a worker", read: func(s Stats) int { return s.Waiting }},
}

// NewOTelObserver resolves the package's OTel instruments and returns the
// default OTel-backed observer. The concrete type is returned so that the
// bean can be exported as [Observer] and as gs.PreStopper.
func NewOTelObserver() (*otelObserver, error) {
	m := otel.Meter(componentName)
	o := &otelObserver{
		meter:  m,
		gauges: make([]metric.Int64ObservableGauge, len(statInstruments)),
		regs:   make(map[string]metric.Registration),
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

	// regs holds one callback per pool instance; a registration under a name
	// already present replaces the previous callback.
	mu   sync.Mutex
	regs map[string]metric.Registration
}

var _ gs.PreStopper = (*otelObserver)(nil)

func (o *otelObserver) Submit(ctx context.Context, instance, status string) {
	o.submits.Add(ctx, 1, metric.WithAttributes(
		attribute.String("instance", instance),
		attribute.String("status", status),
	))
}

// ObserveStats registers a per-pool callback on the shared gauges rather than
// attaching a creation-time callback (which the OTel SDK drops on subsequent
// creations of the same instrument descriptor). It implements [Observer].
func (o *otelObserver) ObserveStats(instance string, read func() Stats) error {
	attrs := metric.WithAttributes(attribute.String("instance", instance))
	insts := make([]metric.Observable, len(o.gauges))
	for i, g := range o.gauges {
		insts[i] = g
	}
	reg, err := o.meter.RegisterCallback(func(_ context.Context, ob metric.Observer) error {
		snap := read()
		for i, inst := range statInstruments {
			ob.ObserveInt64(o.gauges[i], int64(inst.read(snap)), attrs)
		}
		return nil
	}, insts...)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if old, ok := o.regs[instance]; ok {
		old.Unregister()
	}
	o.regs[instance] = reg
	return nil
}

// PreStop implements [gs.PreStopper]: when shutdown begins, before any server
// stops, it unregisters every pool's callback at once. The pools themselves
// are released later, with their beans, so nothing is left reporting a pool
// that is being torn down into the final flush. Idempotent.
func (o *otelObserver) PreStop(ctx context.Context) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for name, reg := range o.regs {
		reg.Unregister()
		delete(o.regs, name)
	}
}
