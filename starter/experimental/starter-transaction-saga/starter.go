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

// Package StarterTransactionSaga contributes the Saga distributed-transaction
// capability defined in [go-spring.org/cloud/experimental/transaction] to a
// Go-Spring application. It is enabled by a blank import:
//
//	import _ "go-spring.org/starter-transaction-saga"
//
// After that the container holds four beans:
//
//   - a transaction.Coordinator — the bundled in-process orchestrator that runs
//     a Saga's steps and compensates in reverse on failure;
//   - a *transaction.StepRegistry — where application code registers each
//     @GlobalTransactional-equivalent method's steps;
//   - a transaction.Store — the in-memory saga log by default, replaced by a
//     durable Store when one is contributed (see below);
//   - a gs.Runner — the startup recovery scan over that Store.
//
// Wrap the business method with the decorator to get the @GlobalTransactional
// effect:
//
//	func RegisterOrder(reg *transaction.StepRegistry) {
//	    reg.Register("OrderService.Place",
//	        transaction.Step{Name: "deduct-inventory", Action: deductInventory, Compensate: restoreInventory},
//	        transaction.Step{Name: "charge-payment", Action: chargePayment, Compensate: refundPayment},
//	    )
//	}
//	place := transaction.GlobalTransactional(coord, reg)
//	err := place(ctx, "OrderService.Place", func(ctx context.Context) error { ... })
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it opens
// no port and starts no server. By default the saga log is kept in memory only —
// enough for the common "one gateway process drives several downstreams" case
// and for tests, but NOT crash-recoverable. Importing a durable-Store starter
// (e.g. starter-transaction-gorm with spring.transaction.saga.store=gorm)
// supplies a transaction.Store bean; because the in-memory default is registered
// with gs.OnMissingBean, that durable Store then takes over both the coordinator
// and the startup recovery scan.
//
// When Config.RecoverOnStart is true (the default) a gs.Runner scans the Store at
// startup and compensates any saga a crash left in flight. Recovery rebuilds each
// saga's steps from the StepRegistry keyed by the persisted method name, so
// applications MUST register their steps at wiring time (bean construction), not
// from inside a custom Runner — otherwise the steps may be absent when the
// recovery Runner runs.
//
// Spans are standard OTel: the coordinator emits a child span per step phase on
// the globals starter-otel installs; without starter-otel the global tracer is
// a no-op.
package StarterTransactionSaga

import (
	"context"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("transaction-saga",
		starter.Kind("transaction"),
		starter.Claims("${spring.transaction.saga}", ""),
		starter.Config[Config](),
	)
	// The registry where application code declares each method's Saga steps. It is
	// a shared, concurrency-safe map, so a single instance serves the whole app.
	gs.Provide(transaction.NewStepRegistry).
		Name("transaction-saga.step-registry").
		Condition(enabled)

	// The default saga-log Store: in-memory, so the framework stays standalone.
	// It steps aside (OnMissingBean) the moment a durable-Store starter contributes
	// its own transaction.Store, which is how crash recovery is switched on without
	// changing this module.
	gs.Provide(func() transaction.Store { return &transaction.MemoryStore{} }).
		Name("transaction-saga.memory-store").
		Condition(enabled, gs.OnMissingBean[transaction.Store]())

	// The in-process coordinator, built from the bound configuration and the
	// autowired Store. Exported as the
	// transaction.Coordinator interface so business code depends on the
	// abstraction, not this construction.
	gs.Provide(newCoordinator,
		gs.IndexArg(0, gs.ContextArg()),
		gs.IndexArg(1, gs.TagArg("${spring.transaction.saga}"))).
		Name("transaction-saga.coordinator").
		Condition(enabled).
		As[transaction.Coordinator]()

	// The startup recovery Runner. It is a no-op under the in-memory default Store
	// (Pending is always empty after a restart) and does real work only with a
	// durable Store.
	gs.Provide(newRecoveryRunner).
		Name("transaction-saga.recovery-runner").
		Condition(enabled, recoverOnStart).
		As[gs.Runner]()
}

// enabled matches when the starter is not explicitly disabled.
var enabled = gs.OnProperty("spring.transaction.saga.enabled").HavingValue("true").MatchIfMissing()

// recoverOnStart matches when startup recovery is not explicitly disabled.
var recoverOnStart = gs.OnProperty("spring.transaction.saga.recover-on-start").HavingValue("true").MatchIfMissing()

// newCoordinator builds the bundled in-process coordinator over the saga-log
// Store and returns it as the concrete [transaction.SagaCoordinator], exported
// as transaction.Coordinator at registration.
func newCoordinator(ctx context.Context, c Config, store transaction.Store, metrics transaction.MetricsObserver, prop traffic.Propagator) *transaction.SagaCoordinator {
	coord := &transaction.SagaCoordinator{Store: store, Metrics: metrics, Prop: prop}
	log.Info(ctx, log.TagAppDef, "create saga coordinator success")
	return coord
}
