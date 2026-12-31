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

// Package StarterTransactionGorm contributes a durable, gorm-backed
// [transaction.Store] to the distributed-transaction capability, so an
// application can recover Saga and TCC instances a crash left in flight. It is
// enabled by a blank import plus one property:
//
//	import _ "go-spring.org/starter-transaction-gorm"
//	# spring.transaction.saga.store=gorm   (Saga)
//	# spring.transaction.tcc.store=gorm    (TCC)
//
// Either key registers the store; one store serves both models, keyed by
// (mode, id). It autowires an existing *gormcore.DB — the wrapper bean every
// gorm driver starter the application imports provides (mysql, postgres, ...);
// with several gorm instances, set spring.transaction.gorm.db-ref to the bean
// name (the spring.gorm entry name) to use — and AutoMigrates the
// transaction_logs table at construction, failing fast if that is not possible.
//
// Because starter-transaction-saga and starter-transaction-tcc register their
// in-memory default Store with gs.OnMissingBean, contributing this Store makes
// that default step aside: the coordinators then write their logs here, and the
// startup recovery Runners read in-flight instances back from here — turning on
// crash recovery without any change to business code.
package StarterTransactionGorm

import (
	"context"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	gormcore "go-spring.org/starter-gorm"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("transaction-gorm",
		starter.Kind("transaction"),
		starter.Claims("${spring.transaction.gorm}", ""),
		starter.Config[Config](),
	)
	// Register the durable Store when either model selected gorm, exported under
	// the transaction.Store interface so it satisfies OnMissingBean in both
	// capability starters. The *gormcore.DB (second arg) is autowired from the
	// container: spring.transaction.gorm.db-ref names the bean when several
	// exist, and an empty value falls back to the single *gormcore.DB.
	gs.Provide(newGormStore,
		gs.IndexArg(0, gs.ContextArg()),
		gs.IndexArg(1, gs.TagArg("${spring.transaction.gorm}")),
		gs.IndexArg(2, gs.TagArg("${spring.transaction.gorm.db-ref:=}")),
	).
		Name("transaction-gorm.store").
		Condition(enabled).
		As[transaction.Store]()
}

// enabled matches when either the Saga or the TCC starter selected the gorm
// store. Both keys are kept because the two capability starters configure
// durability independently even though they share one store.
var enabled = gs.Or(
	gs.OnProperty("spring.transaction.saga.store").HavingValue("gorm"),
	gs.OnProperty("spring.transaction.tcc.store").HavingValue("gorm"),
)

// newGormStore builds the durable store from the bound config and the selected
// *gormcore.DB and returns it as the concrete [GormStore], creating the
// transaction_logs table if absent (fail-fast on error).
func newGormStore(ctx context.Context, _ Config, db *gormcore.DB) (*GormStore, error) {
	if err := Migrate(db.DB); err != nil {
		log.Error(ctx, log.TagAppDef, err, "auto-migrate transaction_logs failed")
		return nil, err
	}
	log.Info(ctx, log.TagAppDef, "create gorm transaction store success")
	return NewGormStore(db.DB), nil
}
