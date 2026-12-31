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

// Package StarterTransactionTCC contributes the TCC (Try / Confirm / Cancel)
// distributed-transaction capability defined in
// [go-spring.org/cloud/experimental/transaction/tcc] to a Go-Spring application. It is
// enabled by a blank import:
//
//	import _ "go-spring.org/starter-transaction-tcc"
//
// After that the container holds four beans:
//
//   - a tcc.Coordinator — the bundled in-process orchestrator that tries every
//     participant and then confirms all of them, or cancels the tried ones on any
//     try failure;
//   - a *tcc.ParticipantRegistry — where application code registers each
//     TCC method's participants;
//   - a transaction.Store — the TCC log, in-memory by default (see the
//     durability note below), replaced by a durable Store when one is
//     contributed;
//   - a gs.Runner — the startup recovery scan over that Store.
//
// Wrap the business method with the decorator to get the
// @GlobalTransactional(TCC) effect:
//
//	func RegisterOrder(reg *tcc.ParticipantRegistry) {
//	    reg.Register("OrderService.Place",
//	        tcc.Participant{Name: "reserve-stock", Try: reserveStock, Confirm: confirmStock, Cancel: cancelStock},
//	        tcc.Participant{Name: "freeze-balance", Try: freezeBalance, Confirm: confirmBalance, Cancel: cancelBalance},
//	    )
//	}
//	place := tcc.GlobalTCC(coord, reg)
//	err := place(ctx, "OrderService.Place", func(ctx context.Context) error { ... })
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it opens
// no port and starts no server. It is the strong-consistency sibling of
// starter-transaction-saga — reach for TCC when a resource must be reserved
// (invisible to other readers) between the try and the commit, and for Saga when
// each step's effect is real and undone by compensation.
//
// By default the TCC log is kept in memory only — enough for the common
// single-process case and for tests, but NOT crash-recoverable. Importing a
// durable-Store starter (spring.transaction.tcc.store=...) supplies a
// transaction.Store bean; because the in-memory default is registered with
// gs.OnMissingBean, that durable Store then takes over both the coordinator and
// the startup recovery scan. Saga and TCC share the one Store bean and its
// (mode, id)-keyed logs.
//
// When Config.RecoverOnStart is true (the default) a gs.Runner scans the Store at
// startup and drives any transaction a crash left in flight to its decided
// outcome. Recovery rebuilds each transaction's participants from the
// ParticipantRegistry keyed by the persisted method name, so applications MUST
// register their participants at wiring time (bean construction), not from inside
// a custom Runner — otherwise the participants may be absent when the recovery
// Runner runs.
//
// Spans are standard OTel: the coordinator emits a child span per participant
// phase on the globals starter-otel installs; without starter-otel the global
// tracer is a no-op.
package StarterTransactionTCC

import (
	"context"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/cloud/experimental/transaction/tcc"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("transaction-tcc",
		starter.Kind("transaction"),
		starter.Claims("${spring.transaction.tcc}", ""),
		starter.Config[Config](),
	)
	// The registry where application code declares each method's TCC participants.
	// It is a shared, concurrency-safe map, so a single instance serves the app.
	gs.Provide(tcc.NewParticipantRegistry).
		Name("transaction-tcc.participant-registry").
		Condition(enabled)

	// The default TCC-log Store: in-memory, so the framework stays standalone. It
	// steps aside (OnMissingBean) the moment a durable-Store starter contributes
	// its own transaction.Store, which is how crash recovery is switched on
	// without changing this module. Saga and TCC share this bean when both
	// starters are imported.
	gs.Provide(func() transaction.Store { return &transaction.MemoryStore{} }).
		Name("transaction-tcc.memory-store").
		Condition(enabled, gs.OnMissingBean[transaction.Store]())

	// The in-process coordinator, built from the bound configuration and the
	// autowired Store. Exported as the tcc.Coordinator
	// interface so business code depends on the abstraction, not this construction.
	gs.Provide(newCoordinator,
		gs.IndexArg(0, gs.ContextArg()),
		gs.IndexArg(1, gs.TagArg("${spring.transaction.tcc}"))).
		Name("transaction-tcc.coordinator").
		Condition(enabled).
		As[tcc.Coordinator]()

	// The startup recovery Runner. It is a no-op under the in-memory default Store
	// (Pending is always empty after a restart) and does real work only with a
	// durable Store.
	gs.Provide(newRecoveryRunner).
		Name("transaction-tcc.recovery-runner").
		Condition(enabled, recoverOnStart).
		As[gs.Runner]()
}

// enabled matches when the starter is not explicitly disabled.
var enabled = gs.OnProperty("spring.transaction.tcc.enabled").HavingValue("true").MatchIfMissing()

// recoverOnStart matches when startup recovery is not explicitly disabled.
var recoverOnStart = gs.OnProperty("spring.transaction.tcc.recover-on-start").HavingValue("true").MatchIfMissing()

// newCoordinator builds the bundled in-process coordinator over the TCC-log
// Store and returns it as the concrete [tcc.TccCoordinator], exported as
// tcc.Coordinator at registration.
func newCoordinator(ctx context.Context, c Config, store transaction.Store, metrics transaction.MetricsObserver, prop traffic.Propagator) *tcc.TccCoordinator {
	coord := &tcc.TccCoordinator{Store: store, Metrics: metrics, Prop: prop}
	log.Info(ctx, log.TagAppDef, "create tcc coordinator success")
	return coord
}
