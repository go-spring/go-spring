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

// Package StarterTransactionATGorm contributes the AT (Automatic Transaction)
// distributed-transaction capability defined in
// [go-spring.org/cloud/experimental/transaction/at] to a Go-Spring application, backed by
// gorm. It is enabled by a blank import:
//
//	import _ "go-spring.org/starter-transaction-at-gorm"
//
// After that the container holds three beans:
//
//   - an at.GlobalLock — the in-memory global row lock providing write-write
//     isolation between concurrent global transactions. The coordinator holds
//     it and the plugin takes it from there, so an application never injects it;
//   - an at.Coordinator — the bundled in-process orchestrator that, on success,
//     drops every branch's undo logs (second-phase commit) and, on failure,
//     restores every changed row from its recorded before-image (second-phase
//     rollback);
//   - a gs.Runner — the startup crash-recovery scan that replays the undo logs
//     a previous run's crash left behind (see RecoverOnStart).
//
// Unlike Saga and TCC, AT needs no business-written compensation and no method
// registry: compensation is derived automatically from the before-image that a
// gorm plugin captures around each DML statement. Wiring is therefore two steps
// per database — migrate the AT tables and install the plugin:
//
//	if err := atgorm.Migrate(db); err != nil { ... }
//	if err := db.Use(atgorm.NewPlugin("account-db", coord)); err != nil { ... }
//
// then run business writes inside an [at.GlobalAT] decorator (or an explicit
// coord.Begin/Commit/Rollback) so the plugin sees the global transaction id on
// the context and self-registers a branch.
//
// Optionally, contribute a durable transaction.Store for the coordinator's
// global log (branches + phase-two decision), so startup recovery follows a
// recorded commit instead of always inferring rollback. Use
// starter-transaction-gorm's store:
//
//	if err := tgorm.Migrate(db); err != nil { ... }
//	gs.Provide(func() transaction.Store { return tgorm.NewGormStore(db) })
//
// Migrate creates the at_undo_log table on the chosen database.
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it opens
// no port and starts no server. It is the transparency-first sibling of
// starter-transaction-saga and starter-transaction-tcc — reach for AT when the
// data lives in a SQL database and you want automatic rollback without writing
// compensation, for TCC when a resource must be reserved between try and commit,
// and for Saga when each step's effect is real and undone by explicit
// compensation.
//
// The global lock and undo log are process-local: this is a single-process AT
// equivalent, not a distributed Seata TC/TM/RM deployment.
//
// Spans are standard OTel: the coordinator emits a child span per branch phase on
// the globals starter-otel installs; without starter-otel the global tracer is
// a no-op.
package StarterTransactionATGorm

import (
	"context"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/cloud/experimental/transaction/at"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("transaction-at-gorm",
		starter.Kind("transaction"),
		starter.Claims("${spring.transaction.at}", ""),
		starter.Config[Config](),
	)
	// The default global row lock: in-memory, so the framework stays standalone. It
	// steps aside (OnMissingBean) the moment a durable-lock starter contributes its
	// own at.GlobalLock. Exported under the interface so the coordinator depends
	// on the abstraction.
	gs.Provide(func() at.GlobalLock { return &at.MemoryGlobalLock{} }).
		Name("transaction-at-gorm.memory-global-lock").
		Condition(enabled, gs.OnMissingBean[at.GlobalLock]()).
		As[at.GlobalLock]()

	// The in-process coordinator, built from the bound configuration and the
	// autowired GlobalLock. Exported as the at.Coordinator
	// interface so business code depends on the abstraction, not this construction.
	// The third argument is an OPTIONAL transaction.Store bean. When the
	// application contributes one (e.g. starter-transaction-gorm's GormStore
	// over a migrated database), the coordinator records each global
	// transaction's branches and phase-two decision, so startup recovery
	// follows the recorded decision instead of always inferring rollback.
	gs.Provide(newCoordinator,
		gs.IndexArg(0, gs.ContextArg()),
		gs.IndexArg(1, gs.TagArg("${spring.transaction.at}")),
		gs.IndexArg(3, gs.TagArg("?")),
	).
		Name("transaction-at-gorm.coordinator").
		Condition(enabled).
		As[at.Coordinator]()

	// The startup crash-recovery Runner. It scans the at_undo_log table of every
	// database the AT plugin was installed on (registered at plugin Initialize
	// time, which is why the plugin must be installed during wiring) and replays
	// the undo logs a previous run's crash left between phase one and phase two.
	gs.Provide(newRecoveryRunner).
		Name("transaction-at-gorm.recovery-runner").
		Condition(enabled, recoverOnStart).
		As[gs.Runner]()
}

// enabled matches when the starter is not explicitly disabled.
var enabled = gs.OnProperty("spring.transaction.at.enabled").HavingValue("true").MatchIfMissing()

// recoverOnStart matches when startup recovery is not explicitly disabled.
var recoverOnStart = gs.OnProperty("spring.transaction.at.recover-on-start").HavingValue("true").MatchIfMissing()

// newCoordinator builds the bundled in-process coordinator over the autowired
// global lock and, when the application contributes one, the durable Store. It
// returns the concrete [at.AtCoordinator], exported as at.Coordinator at
// registration.
func newCoordinator(ctx context.Context, c Config, lock at.GlobalLock, store transaction.Store, metrics transaction.MetricsObserver, prop traffic.Propagator) *at.AtCoordinator {
	coord := at.NewCoordinator()
	coord.Lock = lock
	coord.Store = store
	coord.Metrics = metrics
	coord.Prop = prop
	coord.Retry = at.Retry{MaxRetries: c.Retry.MaxRetries, InitialInterval: c.Retry.Interval}
	log.Debug(ctx, log.TagAppDef, "creating at coordinator")
	return coord
}
