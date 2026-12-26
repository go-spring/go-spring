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

// observe.go is the OTel exporter for [PoolStats]: async instruments whose
// callbacks PULL a snapshot when the meter collects, so the pool side stays
// push-free — however a terminal obtains its instantaneous state (its own
// counters, a driver's accounting) is its business, not this package's.

package connpool

import (
	"context"
	"sync"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// componentName is the instrumentation component name this package reports
// under.
const componentName = "go-spring.org/cloud/connpool"

// Observer is the seam a pool-reporting system plugs into: a pooled client
// registers its name and status source at construction, and the Observer's
// implementation pulls the status whenever ITS system wants numbers — the OTel
// adapter at meter collection, another system on its own schedule. The pull
// shape is the contract: pools push nothing, so a pool costs zero until
// someone asks.
//
// RegisterPool is the whole lifecycle, and the client releases nothing: a
// registration is replaced by a later one under the same name, and ends when
// shutdown begins. The OTel adapter ends them all at once from its PreStop,
// before any server stops; a client that closes mid-process goes on
// reporting its last numbers until then.
type Observer interface {
	// RegisterPool declares one pool. pool is the identity a consumer
	// filters or aggregates by when one process holds several pools (the
	// service label the starters already scope their governance by); status
	// reports the pool's instantaneous [PoolStats].
	RegisterPool(pool string, status func() PoolStats)
}

// NewOTelObserver resolves the layer's instruments and returns the
// default OTel-backed [Observer]. It is registered as the process's
// default bean; an application that reports pools through another system
// contributes its own Observer instead.
// The concrete type is returned so that the bean can be exported as
// [Observer] and as gs.PreStopper.
func NewOTelObserver() (*otelObserver, error) {
	m := otel.Meter(componentName)
	r := &otelObserver{regs: map[string]metric.Registration{}}
	var err error
	r.acquire, err = m.Int64ObservableCounter("connpool.acquire.total",
		metric.WithDescription("Connection acquires by outcome: hit (idle reused), dialed, exhausted, failed"),
		metric.WithUnit("{acquire}"))
	if err != nil {
		return nil, errutil.Explain(err, "connpool: register connpool.acquire.total")
	}
	r.idle, err = m.Int64ObservableGauge("connpool.conn.idle",
		metric.WithDescription("Connections currently parked idle in the pool"),
		metric.WithUnit("{connection}"))
	if err != nil {
		return nil, errutil.Explain(err, "connpool: register connpool.conn.idle")
	}
	r.active, err = m.Int64ObservableGauge("connpool.conn.active",
		metric.WithDescription("Connections currently held by acquirers"),
		metric.WithUnit("{connection}"))
	if err != nil {
		return nil, errutil.Explain(err, "connpool: register connpool.conn.active")
	}
	r.limit, err = m.Int64ObservableGauge("connpool.conn.limit",
		metric.WithDescription("The configured connection ceilings: the denominators that turn active and idle into water levels"),
		metric.WithUnit("{connection}"))
	if err != nil {
		return nil, errutil.Explain(err, "connpool: register connpool.conn.limit")
	}
	r.m = m
	return r, nil
}

// otelObserver adapts the registered pools onto OTel async instruments:
// one callback per pool, pulled at meter collection. The pool identity rides
// the pool ATTRIBUTE, never the metric name — every pool shares one
// vocabulary, the same fixed-name-plus-pool-tag shape HikariCP and the
// db.client.connection.* semantic conventions settled on.
type otelObserver struct {
	m       metric.Meter
	acquire metric.Int64ObservableCounter
	idle    metric.Int64ObservableGauge
	active  metric.Int64ObservableGauge
	limit   metric.Int64ObservableGauge

	// regs holds one callback per pool name; a registration under a name
	// already present replaces the previous callback.
	mu   sync.Mutex
	regs map[string]metric.Registration
}

var _ gs.PreStopper = (*otelObserver)(nil)

// RegisterPool implements [Observer].
func (r *otelObserver) RegisterPool(pool string, status func() PoolStats) {
	reg, err := r.m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s := status()
		poolAttr := attribute.String("pool", pool)
		o.ObserveInt64(r.acquire, int64(s.Hit), metric.WithAttributes(poolAttr, attribute.String("outcome", "hit")))
		o.ObserveInt64(r.acquire, int64(s.Dialed), metric.WithAttributes(poolAttr, attribute.String("outcome", "dialed")))
		o.ObserveInt64(r.acquire, int64(s.Exhausted), metric.WithAttributes(poolAttr, attribute.String("outcome", "exhausted")))
		o.ObserveInt64(r.acquire, int64(s.DialFailed), metric.WithAttributes(poolAttr, attribute.String("outcome", "failed")))
		o.ObserveInt64(r.idle, int64(s.Idle), metric.WithAttributes(poolAttr))
		o.ObserveInt64(r.active, int64(s.Active), metric.WithAttributes(poolAttr))
		o.ObserveInt64(r.limit, int64(s.MaxActive), metric.WithAttributes(poolAttr, attribute.String("kind", "active")))
		o.ObserveInt64(r.limit, int64(s.MaxIdle), metric.WithAttributes(poolAttr, attribute.String("kind", "idle")))
		return nil
	}, r.acquire, r.idle, r.active, r.limit)
	if err != nil {
		// Instrument registration already succeeded at construction; a
		// callback failure here means the meter is broken for everyone —
		// report the pool as unobserved rather than fail the client.
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.regs[pool]; ok {
		old.Unregister()
	}
	r.regs[pool] = reg
}

// PreStop implements [gs.PreStopper]: when shutdown begins, before any server
// stops, it unregisters every pool callback at once. The pools themselves
// close later, with their beans, so nothing is left reporting a pool that is
// being torn down into the final flush. Idempotent.
func (r *otelObserver) PreStop(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, reg := range r.regs {
		reg.Unregister()
		delete(r.regs, name)
	}
}
