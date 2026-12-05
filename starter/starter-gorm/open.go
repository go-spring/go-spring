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

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	gormobserve "go-spring.org/starter-gorm/observe"
	gormresilience "go-spring.org/starter-gorm/resilience"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

// Options carries the per-instance inputs a dialect starter hands to [Open]: the
// observability label, the teardown closers for driver-scoped state (discovery
// watches, registered TLS configs), and the container's facilities. The first
// group comes from the dialect's build (via [Spec]); the last is filled by
// [NewDB], whose caller — a dialect starter's wiring — is the only place the
// runtime composition root is reachable, since a dialect never depends on
// cloud/governance.
type Options struct {
	Engine  string   // db.system + service label (e.g. "mysql", "postgresql")
	Service string   // precomputed label.ServiceLabel for this instance
	Closers []func() // teardown hooks run by Destroy before the pool closes

	// Center is the container's runtime (see [governance.Runtime]); [Open]
	// applies it while assembling, so the returned DB is complete. It is one
	// object rather than a parameter per capability so this field — which every
	// dialect's wiring fills — stays stable as capabilities are added. The center
	// must carry a [resilience.Manager] — the container always supplies one — so a
	// hand-built DB (an example, a test) must supply one too: a nil center is a
	// construction error, never a graceful downgrade.
	Center *governance.Runtime

	// Picker is the addressing face of the discovery chain the dialect built,
	// nil when the entry dials a fixed address. Injected into the governance
	// executor so every ROUND of a statement picks its endpoint.
	Picker *loadbalance.Chain

	// Baseline is this DB's static timeout/retry baseline, threaded from the
	// Spec's embedded [resilience.TimeoutRetry] via [WithBaseline].
	Baseline resilience.TimeoutRetry

	// NoRetryWhen is the per-DB retry guard threaded from [Spec.NoRetryWhen]
	// to [gormresilience.ApplyCallbacks]: asked with each statement's context,
	// a true answer makes that statement run once.
	NoRetryWhen func(context.Context) bool
}

// DB is the wrapper bean gorm clients are injected as, shared verbatim by every
// dialect starter. It embeds *gorm.DB so all gorm methods promote unchanged —
// gorm's whole API is the promoted surface, and the observe/resilience hooks are
// installed on the DB itself, so there is no per-method wrapper to hide the raw
// handle behind.
type DB struct {
	*gorm.DB

	engine       string
	serviceLabel string
	closers      []func()
	exec         chain.Executor // from governance.Runtime.ExecutorFor; the center is required to carry a manager
}

// Open opens gorm with the given dialector, applies the pool settings and runs
// the registered customizers, installs the shared observe plugin and the
// governance-driven resilience stack, failing fast (and closing the pool) on any
// error, then returns the wrapped DB.
//
// Assembly completes here: the DB is fully observed AND governed on return.
// There is no Init hook and nothing patches the DB afterwards — governance is
// applied HERE from opt.Params rather than by the wiring, so a DB cannot
// exist half-assembled. The startup connectivity check is still a separate probe
// run by the wiring (the package [Ping]), after Open returns, so the client is
// complete before it is probed.
func Open(dialector gorm.Dialector, pool PoolConfig, opt Options) (*DB, error) {
	db, err := gorm.Open(dialector, GormConfig(pool))
	if err != nil {
		return nil, errutil.Explain(err, "gorm open")
	}
	if err := ApplyPool(db, pool); err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm pool")
	}
	if err := ApplyDBCustomizers(db); err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm customizer")
	}
	o := &DB{
		DB:           db,
		engine:       opt.Engine,
		serviceLabel: opt.Service,
		closers:      opt.Closers,
	}
	// The observe plugin is part of what the client IS, not a later assembly
	// step, so it is installed here rather than from a lifecycle hook. It MUST
	// run before the governance callbacks below: its Initialize captures the
	// dialect's own gorm:<op> processors, which the governance layer then
	// replaces — install it after and it would capture the wrappers instead of
	// the SQL builders.
	// opFor supplies each call's identity to the resilience callbacks below: the
	// plugin's builder, wired here so the plugin (which knows the dialect's SQL
	// and the operation kind) and the executor meet at the wrap point.
	plugin := gormobserve.NewPlugin(o.engine, opt.Center.Traffic)
	if err := o.DB.Use(plugin); err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm observe")
	}
	opFor := plugin.Operation
	// Governance is applied in the constructor, not by the wiring, so the DB is
	// complete the moment Open returns. The executor comes from the one place
	// that composition lives ([governance.Runtime.ExecutorFor]), which requires
	// the center to carry a [resilience.Manager] — the container always supplies
	// it — and panics on a nil center. The
	// manager resolves the backing executor lazily, on each Execute, so this call
	// order relative to the center's wiring is irrelevant, and the fault
	// injector is nil-safe (a transparent pass-through with no injector).
	// Options.Picker is a typed pointer so a dialect can leave it nil for a
	// fixed address; the runtime takes an interface, where a typed nil is NOT
	// nil and would wrap an unarmed chain that panics on the first pick.
	// Normalise here, at the boundary.
	var picker loadbalance.Picker
	if opt.Picker != nil {
		picker = opt.Picker
	}
	o.exec = opt.Center.ExecutorFor(o.engine, o.serviceLabel, picker, opt.Baseline)
	if err := gormresilience.ApplyCallbacks(o.DB, o.exec, o.serviceLabel, opFor, gormresilience.NoRetryWhen(opt.NoRetryWhen)); err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm resilience")
	}
	return o, nil
}

// Destroy is the gs destroy method: closes the resilience executor (if applied),
// runs the driver-registered teardown closers (stopping discovery watches,
// deregistering TLS configs), then closes the underlying connection pool.
func (o *DB) Destroy() error {
	if o.exec != nil {
		_ = o.exec.Close()
	}
	for _, c := range o.closers {
		if c != nil {
			c()
		}
	}
	return closeSQL(o.DB)
}

// closeSQL closes the underlying connection pool. It is a no-op (returning nil)
// when db has no *sql.DB behind it.
func closeSQL(db *gorm.DB) error {
	if sqlDB, err := db.DB(); err == nil {
		return sqlDB.Close()
	}
	return nil
}
