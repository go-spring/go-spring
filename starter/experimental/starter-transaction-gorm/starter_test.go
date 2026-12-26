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

package StarterTransactionGorm

import (
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-gorm-sqlite" // the gorm family, providing *gormcore.DB
	"go-spring.org/stdlib/testing/assert"
)

// TestStoreIsWiredFromGormFamily runs the registration through the container
// against what a gorm dialect starter really provides. The Store used to ask
// for a bare *gorm.DB, which no starter provides, so it could never be built
// in an application that used the framework's own gorm family.
func TestStoreIsWiredFromGormFamily(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.gorm.tx.backend", "sqlite")
		// Each connection opens its own in-memory store, so one connection
		// keeps the migrated table visible to the store.
		app.Property("spring.gorm.tx.file", ":memory:")
		app.Property("spring.gorm.tx.max-open-conns", "1")
		app.Property("spring.transaction.saga.store", "gorm")
	}).RunTest(t, func(ts *struct {
		Store transaction.Store `autowire:""`
	}) {
		store, ok := ts.Store.(*GormStore)
		if !ok {
			t.Fatalf("Store bean is %T, want *GormStore", ts.Store)
		}
		assert.That(t, store.DB.Migrator().HasTable(&transactionLogRow{})).True()
	})
}
