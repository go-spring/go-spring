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

package StarterTransactionATGorm

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/cloud/experimental/transaction/at"
	tgorm "go-spring.org/starter-transaction-gorm"
	"go-spring.org/stdlib/testing/assert"
	sqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newStoreDB opens a fresh in-memory sqlite database and migrates the AT undo
// table plus starter-transaction-gorm's model-neutral transaction_logs table.
// MaxOpenConns=1 keeps the shared :memory: database on one connection.
func newStoreDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	assert.Error(t, err).Nil()
	sqlDB, err := db.DB()
	assert.Error(t, err).Nil()
	sqlDB.SetMaxOpenConns(1)
	assert.Error(t, Migrate(db)).Nil()
	assert.Error(t, tgorm.Migrate(db)).Nil()
	return db
}

func TestStoreRoundTrip(t *testing.T) {
	store := tgorm.NewGormStore(newStoreDB(t))
	ctx := context.Background()
	run := transaction.Log{
		ID: "xid-1", Mode: transaction.ModeAT, Status: 3, Done: []string{"db1", "db2"},
	}
	assert.Error(t, store.Save(ctx, run)).Nil()

	got, err := store.Load(ctx, transaction.ModeAT, "xid-1")
	assert.Error(t, err).Nil()
	assert.That(t, got.ID).Equal("xid-1")
	assert.That(t, got.Mode).Equal(transaction.ModeAT)
	assert.Number(t, got.Status).Equal(3)
	assert.That(t, got.Done).Equal([]string{"db1", "db2"})

	logs, err := store.List(ctx, transaction.ModeAT)
	assert.Error(t, err).Nil()
	assert.Number(t, len(logs)).Equal(1)

	assert.Error(t, store.Delete(ctx, transaction.ModeAT, "xid-1")).Nil()
	if _, err := store.Load(ctx, transaction.ModeAT, "xid-1"); !errors.Is(err, transaction.ErrLogNotFound) {
		t.Fatalf("want ErrLogNotFound after delete, got %v", err)
	}
}

func TestStoreOverwritesAndSeparatesModes(t *testing.T) {
	store := tgorm.NewGormStore(newStoreDB(t))
	ctx := context.Background()

	assert.Error(t, store.Save(ctx, transaction.Log{ID: "same", Mode: transaction.ModeAT, Status: 1})).Nil()
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "same", Mode: transaction.ModeSaga, Status: 2})).Nil()
	// Same (mode, id) overwrites.
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "same", Mode: transaction.ModeAT, Status: 9})).Nil()

	atLog, err := store.Load(ctx, transaction.ModeAT, "same")
	assert.Error(t, err).Nil()
	assert.Number(t, atLog.Status).Equal(9)
	sagaLog, err := store.Load(ctx, transaction.ModeSaga, "same")
	assert.Error(t, err).Nil()
	assert.Number(t, sagaLog.Status).Equal(2)
}

// storeBranch is a minimal at.Branch for the recovery integration test.
type storeBranch struct {
	id        string
	commits   int
	rollbacks int
}

func (b *storeBranch) ID() string                             { return b.id }
func (b *storeBranch) Commit(context.Context, string) error   { b.commits++; return nil }
func (b *storeBranch) Rollback(context.Context, string) error { b.rollbacks++; return nil }

// TestRecoverThroughGormStore proves the wiring end to end: a begun transaction
// persisted in the gorm store is rolled back by Recover (no decision recorded),
// and a recorded commit decision is replayed as commit.
func TestRecoverThroughGormStore(t *testing.T) {
	store := tgorm.NewGormStore(newStoreDB(t))
	ctx := context.Background()

	c := at.NewCoordinator()
	c.Store = store
	b := &storeBranch{id: "db1"}
	c.Enroll(b)

	_, xid := c.Begin(ctx)
	assert.Error(t, c.Register(ctx, xid, b)).Nil()
	_, err := c.Recover(ctx)
	assert.Error(t, err).Nil()
	assert.That(t, b.rollbacks).Equal(1)
	entry, err := store.Load(ctx, transaction.ModeAT, xid)
	assert.Error(t, err).Nil()
	assert.That(t, at.Status(entry.Status)).Equal(at.StatusRolledBack)

	// A persisted commit decision is replayed as commit.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID: "xid-2", Mode: transaction.ModeAT, Status: int(at.StatusCommitting), Done: []string{"db1"},
	})).Nil()
	_, err = c.Recover(ctx)
	assert.Error(t, err).Nil()
	assert.That(t, b.commits).Equal(1)
	entry, err = store.Load(ctx, transaction.ModeAT, "xid-2")
	assert.Error(t, err).Nil()
	assert.That(t, at.Status(entry.Status)).Equal(at.StatusCommitted)
}
