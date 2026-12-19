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

// client.go is the "resource entity" concept of this starter: the Client
// wrapper TDengine connections are injected as — a *sql.DB pool whose
// connections route statements through the applied executor — plus its lifecycle
// (Destroy) and the service label. The guard lives on the connections the pool
// hands out (installed by the guarded connector), not on this type, so the raw
// *sql.DB is embedded and its whole method set is promoted unchanged.

package StarterTDengine

import (
	"database/sql"
	"database/sql/driver"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
)

// Client is the wrapper bean TDengine connections are injected as. It embeds
// the raw *sql.DB pool, so the whole database/sql method set is promoted
// unchanged. That is the right shape here because the pool itself is not
// instrumented: the per-statement guard rides the connections the pool hands out
// (the guardedConnector [NewClient] installs), so this type is a holder, not a
// per-method interceptor. [NewClient] is the only constructor, so a pool can
// never exist without its per-conn guard, and every statement still flows
// through the guard.
type Client struct {
	// *sql.DB is embedded. The pool carries no instrumentation of its own (the
	// guarded connector installed on its connections does), so its methods are
	// promoted rather than re-declared one by one.
	*sql.DB

	// slot is the per-statement guard every pooled connection consults; the
	// call chain (and the executor it owns) lives on it.
	slot *clientSlot

	// stopPoolMetrics unregisters this client's pool from the Observer on
	// Destroy; nil when pool metrics are off (see [NewClient]).
	stopPoolMetrics func()
}

// stats reports the pool's live accounting in the family's shape. The water
// levels and the wait count are database/sql's own; the ceilings are the
// configured ones (database/sql's MaxOpenConnections reads 0 when unlimited);
// the two dial outcomes are counted at [guardedConnector.Connect], the one
// place a connection is born.
// Hit is not observable through database/sql — it keeps no reuse counter — so
// it stays zero: reuse reads as Idle/Active water levels, not as a rate.
func (o *Client) stats() connpool.PoolStats {
	st := o.DB.Stats()
	s := connpool.PoolStats{
		Active:     st.InUse,
		Idle:       st.Idle,
		MaxActive:  o.slot.maxActive,
		MaxIdle:    o.slot.maxIdle,
		Dialed:     o.slot.dialed.Load(),
		Exhausted:  uint64(st.WaitCount),
		DialFailed: o.slot.dialFailed.Load(),
	}
	if st.OpenConnections > 0 {
		s.Endpoints = 1
	}
	return s
}

// SetCallWrapper installs wrap over the client's statement chain from now on.
// wrap is handed the current head and must return a layer that delegates down
// to it — a layer that cuts the call off would bypass the executor.
//
// Build-time only: call it after the client is assembled and before the first
// statement.
func (o *Client) SetCallWrapper(wrap func(InnerCall) InnerCall) {
	o.slot.chain = wrap(o.slot.chain)
}

// NewClient builds a Client over a taosWS connector, fixing its identity,
// installing the per-statement guard and applying governance. It owns the pool
// construction: it creates the shared connection slot the guard lives on, wraps
// connector so every pooled connection routes statements through the slot, opens
// the pool, and applies the pool sizes from c. connector must be a ready-to-use
// driver.Connector (parsed DSN + dialer) — it is normally the Driver's product.
//
// center carries the container's facilities (see [outbound.Runtime]), and is
// applied HERE so a Client cannot exist half-assembled: there is no Init step,
// no later patching, and nothing the container has to remember to call. It
// resolves the executor once — [outbound.Runtime.ExecutorFor] — and installs
// it on the slot every pooled connection consults. A hand-built client must
// supply a [outbound.Runtime] over a
// [resilience.Manager]: [outbound.Runtime.ResilienceClient] is required,
// so a nil center is a construction error — never a graceful
// downgrade. The manager resolves its backing
// executor lazily, so the call order relative to the center's wiring is
// irrelevant.
func NewClient(connector driver.Connector, c Config, runtime *outbound.Runtime) *Client {
	service := serviceLabel(c)
	slot := &clientSlot{prop: runtime.Traffic}
	slot.chain = NewGuardCall(NewRawCall(),
		runtime.ExecutorFor("tdengine", service, nil, c.TimeoutRetry), service)
	slot.maxActive, slot.maxIdle = c.Pool.MaxActive, c.Pool.MaxIdle
	db := sql.OpenDB(guardedConnector{base: connector, slot: slot})
	db.SetMaxOpenConns(c.Pool.MaxActive)
	db.SetMaxIdleConns(c.Pool.MaxIdle)
	db.SetConnMaxLifetime(c.Pool.MaxLifetime)
	cl := &Client{DB: db, slot: slot}
	// THE one place pool metrics are wired: when the runtime carries a pool
	// observer, the client's Stats snapshot is registered under the service
	// label and pulled at meter collection. [Client.Destroy] unregisters it.
	if runtime.PoolObserver != nil {
		cl.stopPoolMetrics = runtime.PoolObserver.RegisterPool(service, cl.stats)
	}
	return cl
}

// Destroy is the gs destroy method: it closes the resilience executor and the
// connection pool. The executor is always present — [NewClient] installs one
// unconditionally — and its Close is best-effort; the pool's error is returned.
// The pool's metric registration is dropped first so its final numbers stop
// counting.
func (o *Client) Destroy() error {
	if o.stopPoolMetrics != nil {
		o.stopPoolMetrics()
	}
	_ = o.slot.chain.Release(true)
	return o.DB.Close()
}

// serviceLabel derives a stable resilience service key for a client, so
// limiter and breaker state is scoped per TDengine instance rather than per
// statement.
func serviceLabel(c Config) string {
	addr := dsnAddr(c.DSN)
	return label.ServiceLabel("tdengine", addr)
}
