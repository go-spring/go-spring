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

package gormcore

import (
	"context"
	"database/sql"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

// Spec is the per-instance result of a dialect's Build: everything [NewDB] needs
// beyond the dialect's own literal labels. Closers are run on teardown (and on
// open failure) to release driver-scoped state such as discovery watches and
// registered TLS configs.
type Spec struct {
	// Engine is the dialect's db.system ("mysql", "postgresql", ...), the
	// observability and governance name of the client.
	Engine    string
	Dialector gorm.Dialector
	Pool      PoolConfig
	Service   string // governance service label (precomputed label.ServiceLabel)
	Closers   []func()

	// Picker is the addressing face of the discovery chain the dialect built,
	// nil when the entry dials a fixed address (or the mesh owns routing). It
	// travels to [Open], which injects it into the governance executor so every
	// ROUND of a statement picks its endpoint — a retry re-picks, excluding the
	// peers the call already failed against.
	Picker *loadbalance.Chain

	// OpenEndpoint opens (does not dial) a database/sql pool for one discovered
	// "host:port". Nil for a fixed-address or mesh entry, where the single pool
	// gorm opened is the whole story. With it set, [Open] routes every governed
	// round to the pool of the peer that round picked.
	OpenEndpoint func(addr string) (*sql.DB, error)

	// SeedAddr is the discovered endpoint the dialect opened the gorm client
	// over (the seed pool). [Open] registers it as the fallback for calls that
	// run outside any governed round.
	SeedAddr string

	// Resolver re-reads the service's live endpoint snapshot. The router uses it
	// to reclaim pools for endpoints that left; selection freshness lives in
	// the resolver itself, which the picker reads on every Pick.
	Resolver discovery.Resolver

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction.
	resilience.TimeoutRetry

	// NoRetryWhen is the per-DB retry guard: nil for an ordinary dialect, a
	// predicate for one whose statements register a side effect a repeat would
	// duplicate (a Seata AT branch). See [gormresilience.NoRetryWhen].
	NoRetryWhen func(context.Context) bool
}

// NewDB assembles the client for one configured entry from the dialect's [Spec]:
// [Open] (which installs the observe plugin and the governance-driven resilience
// stack), the teardown closers on any failure, and the opt-in startup ping. It is
// the construction half of an entry; the registration half — the gs.Module, the
// per-entry *DB bean and its name, the paired health.Indicator and the
// ${discovery} binding — lives in each dialect starter, so a reader of that
// starter sees exactly what it registers.
//
// runtime is the container's composition root (see [outbound.Runtime]); ping
// runs the startup connectivity probe (the entry's ping key), whose window is
// spec.Pool.PingTimeout (0 = 1500ms). When ping is false nothing connects at
// construction: gorm's automatic ping is disabled (see [GormConfig]).
func NewDB(ctx context.Context, spec Spec, runtime *outbound.Runtime, ping bool) (*DB, error) {
	db, err := Open(spec, runtime)
	if err != nil {
		return nil, err
	}
	if ping {
		if err := StartupPing(ctx, db, spec.Pool.PingTimeout); err != nil {
			_ = db.Destroy()
			return nil, err
		}
	}
	return db, nil
}

// StartupPing is the startup connectivity probe enabled by the entry's ping
// key: it pings the assembled DB within timeout (0 = 1500ms) so an unreachable
// database surfaces during boot rather than on the first query. Open itself
// does not connect (gorm's automatic ping is disabled). HealthCheck goes
// straight to the raw pool on purpose: it is a connectivity check, not business
// traffic, so it must not open a span or spend limiter/breaker budget. A caller
// that gets an error abandons the DB and destroys it.
func StartupPing(ctx context.Context, db *DB, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := HealthCheck(pctx, db); err != nil {
		return errutil.Explain(err, "gorm: startup ping failed")
	}
	return nil
}

// runClosers runs the driver-registered teardown hooks, tolerating nils, so an
// entry that fails to assemble releases exactly the driver-scoped state its
// dialect had already acquired (discovery watches, registered TLS configs).
func runClosers(closers []func()) {
	for _, closer := range closers {
		if closer != nil {
			closer()
		}
	}
}
