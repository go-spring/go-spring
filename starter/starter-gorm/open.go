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
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	gormobserve "go-spring.org/starter-gorm/observe"
	gormresilience "go-spring.org/starter-gorm/resilience"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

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
	exec         chain.Executor // governance executor WITH the endpoint picker
	txExec       chain.Executor // same stack WITHOUT the picker: statements inside a transaction run on the tx's bound connection
	router       *endpointPool  // nil for a fixed-address or mesh entry
}

// Open opens gorm with the spec's dialector, applies the pool settings and
// runs the registered customizers, installs the shared observe plugin and the
// governance-driven resilience stack, failing fast (and closing the pool) on any
// error, then returns the wrapped DB.
//
// Assembly completes here: the DB is fully observed AND governed on return.
// There is no Init hook and nothing patches the DB afterwards — governance is
// applied HERE from the spec rather than by the wiring, so a DB cannot exist
// half-assembled. The startup connectivity check is still a separate probe run
// by the wiring (the package [Ping]), after Open returns, so the client is
// complete before it is probed.
//
// runtime is the container's composition root; it must carry a
// [resilience.Manager] — the container always supplies one — so a hand-built DB
// (an example, a test) must supply one too: a nil runtime is a construction
// error, never a graceful downgrade. On failure Open runs the spec's closers
// itself, so nothing the dialect built outlives the attempt.
func Open(spec Spec, runtime *outbound.Runtime) (*DB, error) {
	db, err := open(spec, runtime)
	if err != nil {
		runClosers(spec.Closers)
		return nil, err
	}
	return db, nil
}

func open(spec Spec, runtime *outbound.Runtime) (*DB, error) {
	db, err := gorm.Open(spec.Dialector, GormConfig(spec.Pool))
	if err != nil {
		return nil, errutil.Explain(err, "gorm open")
	}
	// The seed pool is the one gorm opened. It backs every call that runs
	// outside a governed round and doubles as the reporting handle for
	// db.DB(); the router owns it from here on (Destroy closes it).
	sqlDB, err := db.DB()
	if err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm pool")
	}
	if err := applyPoolSQL(sqlDB, spec.Pool); err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm pool")
	}
	if err := ApplyDBCustomizers(db); err != nil {
		_ = closeSQL(db)
		return nil, errutil.Explain(err, "gorm customizer")
	}
	o := &DB{
		DB:           db,
		engine:       spec.Engine,
		serviceLabel: spec.Service,
		closers:      spec.Closers,
	}
	// Spec.Picker is a typed pointer so a dialect can leave it nil for a
	// fixed address; the runtime takes an interface, where a typed nil is NOT
	// nil and would wrap an unarmed chain that panics on the first pick.
	// Normalise here, at the boundary.
	var picker loadbalance.Picker
	if spec.Picker != nil {
		picker = spec.Picker
	}
	// Error cleanup: once the router exists it owns the seed pool, so a later
	// failure must close through it rather than through closeSQL.
	cleanup := func() {
		if o.router != nil {
			_ = o.router.Close()
			return
		}
		_ = closeSQL(db)
	}
	if spec.OpenEndpoint != nil {
		o.router = newEndpointPool(o.serviceLabel, spec.SeedAddr, sqlDB, spec.OpenEndpoint, picker, spec.Resolver, spec.Pool)
		// gorm copies ConnPool into Statement.ConnPool at Open and clauses clone
		// from it, so BOTH handles must point at the router or callbacks and
		// transactions would keep using the seed pool.
		db.ConnPool = o.router
		db.Statement.ConnPool = o.router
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
	plugin := gormobserve.NewPlugin(o.engine, runtime.Traffic)
	if err := o.DB.Use(plugin); err != nil {
		cleanup()
		return nil, errutil.Explain(err, "gorm observe")
	}
	opFor := plugin.Operation
	// Governance is applied in the constructor, not by the wiring, so the DB is
	// complete the moment Open returns. The executor comes from the one place
	// that composition lives ([outbound.Runtime.ExecutorFor]), which requires
	// the center to carry a [resilience.Manager] — the container always supplies
	// it — and panics on a nil center. The
	// manager resolves the backing executor lazily, on each Execute, so this call
	// order relative to the center's wiring is irrelevant, and the fault
	// injector is nil-safe (a transparent pass-through with no injector).
	cbOpts := []gormresilience.Option{gormresilience.NoRetryWhen(spec.NoRetryWhen)}
	o.exec = runtime.ExecutorFor(o.engine, o.serviceLabel, picker, spec.TimeoutRetry)
	if o.router != nil {
		// A statement inside a transaction runs on the tx's bound connection, so
		// it must not be picked for: this executor is the same protection stack
		// WITHOUT addressing. The callbacks also mark in-tx statements NoRetry.
		o.txExec = runtime.ExecutorFor(o.engine, o.serviceLabel, nil, spec.TimeoutRetry)
		cbOpts = append(cbOpts, gormresilience.WithTransactionExecutor(o.txExec))
	}
	if err := gormresilience.ApplyCallbacks(o.DB, o.exec, o.serviceLabel, opFor, cbOpts...); err != nil {
		cleanup()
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
	if o.txExec != nil {
		_ = o.txExec.Close()
	}
	for _, c := range o.closers {
		if c != nil {
			c()
		}
	}
	if o.router != nil {
		return o.router.Close()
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
