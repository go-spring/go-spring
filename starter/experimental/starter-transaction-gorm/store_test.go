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
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/cloud/experimental/transaction/tcc"
	"go-spring.org/stdlib/testing/assert"
	sqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newTestStore opens a fresh in-memory sqlite database and migrates the schema.
func newTestStore(t *testing.T) *GormStore {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	assert.Error(t, err).Nil()
	assert.Error(t, db.AutoMigrate(&transactionLogRow{})).Nil()
	return &GormStore{DB: db}
}

func TestGormStore_SaveLoadDeleteList(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	// A running saga: interrupted while running c, having completed a and b.
	running := transaction.Log{
		ID:         "run",
		Mode:       transaction.ModeSaga,
		Method:     "Svc.Do",
		Status:     int(transaction.StatusRunning),
		Done:       []string{"a", "b"},
		InProgress: "c",
		Results:    map[string]any{"a": "ra", "b": "rb"},
	}
	assert.Error(t, store.Save(ctx, running)).Nil()

	// A terminal saga kept for inspection.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID: "gone", Mode: transaction.ModeSaga, Method: "Svc.Do",
		Status: int(transaction.StatusCompensated),
	})).Nil()

	// Load round-trips the fields (string results survive JSON cleanly).
	got, err := store.Load(ctx, transaction.ModeSaga, "run")
	assert.Error(t, err).Nil()
	assert.That(t, got.ID).Equal("run")
	assert.That(t, got.Mode).Equal(transaction.ModeSaga)
	assert.That(t, got.Method).Equal("Svc.Do")
	assert.That(t, got.Status).Equal(int(transaction.StatusRunning))
	assert.That(t, got.InProgress).Equal("c")
	assert.Slice(t, got.Done).Equal([]string{"a", "b"})
	assert.That(t, got.Results["a"]).Equal("ra")
	assert.That(t, got.Results["b"]).Equal("rb")

	// List returns every saga log in the store; filtering by status is the
	// caller's job.
	logs, err := store.List(ctx, transaction.ModeSaga)
	assert.Error(t, err).Nil()
	assert.That(t, len(logs)).Equal(2)

	// Delete removes it; Load then reports not found and List sees one fewer.
	assert.Error(t, store.Delete(ctx, transaction.ModeSaga, "run")).Nil()
	_, err = store.Load(ctx, transaction.ModeSaga, "run")
	assert.Error(t, err).Is(transaction.ErrLogNotFound)
	logs, err = store.List(ctx, transaction.ModeSaga)
	assert.Error(t, err).Nil()
	assert.That(t, len(logs)).Equal(1)

	// Deleting an absent key is not an error.
	assert.Error(t, store.Delete(ctx, transaction.ModeSaga, "run")).Nil()
}

func TestGormStore_ModePartitionsKeys(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	// The same business id under both modes must not collide.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID: "order-1", Mode: transaction.ModeSaga, Status: int(transaction.StatusRunning),
	})).Nil()
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID: "order-1", Mode: transaction.ModeTCC, Status: int(tcc.StatusTrying),
	})).Nil()

	sagaLog, err := store.Load(ctx, transaction.ModeSaga, "order-1")
	assert.Error(t, err).Nil()
	assert.That(t, sagaLog.Status).Equal(int(transaction.StatusRunning))

	tccLog, err := store.Load(ctx, transaction.ModeTCC, "order-1")
	assert.Error(t, err).Nil()
	assert.That(t, tccLog.Status).Equal(int(tcc.StatusTrying))

	sagaLogs, err := store.List(ctx, transaction.ModeSaga)
	assert.Error(t, err).Nil()
	assert.That(t, len(sagaLogs)).Equal(1)
}

func TestGormStore_MissingLoadReturnsNotFound(t *testing.T) {
	_, err := newTestStore(t).Load(context.Background(), transaction.ModeSaga, "nope")
	assert.Error(t, err).Is(transaction.ErrLogNotFound)
}

func TestGormStore_EndToEndExecuteThenRecover(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	// A live execution that fails on its last step: the coordinator compensates
	// and keeps a terminal Compensated log.
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	_, err = coord.Execute(ctx, transaction.Saga{
		ID:     "live",
		Method: "Svc.Do",
		Steps: []transaction.Step{
			{Name: "a", Action: func(context.Context) (any, error) { return "ra", nil },
				Compensate: func(context.Context, any) error { return nil }},
			{Name: "b", Action: func(context.Context) (any, error) { return nil, errors.New("boom") }},
		},
	})
	assert.Error(t, err).NotNil()
	log, err := store.Load(ctx, transaction.ModeSaga, "live")
	assert.Error(t, err).Nil()
	assert.That(t, log.Status).Equal(int(transaction.StatusCompensated))

	// Simulate a crash mid-flight: a running log with a completed then an
	// in-progress step, as it would have been persisted before the process died.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID:         "crashed",
		Mode:       transaction.ModeSaga,
		Method:     "Svc.Do",
		Status:     int(transaction.StatusRunning),
		Done:       []string{"a"},
		InProgress: "b",
		Results:    map[string]any{"a": "ra"},
	})).Nil()

	// A fresh coordinator over the same durable store recovers it: backward
	// recovery compensates the in-flight b first, then the completed a.
	var order []string
	coord2, err := transaction.NewCoordinator()
	if err == nil {
		coord2.Store = store
	}
	assert.That(t, err).Nil()
	res, err := coord2.Recover(ctx, transaction.Saga{
		ID:     "crashed",
		Method: "Svc.Do",
		Steps: []transaction.Step{
			{Name: "a", Action: func(context.Context) (any, error) { return "ra", nil },
				Compensate: func(context.Context, any) error { order = append(order, "!a"); return nil }},
			{Name: "b", Action: func(context.Context) (any, error) { return "rb", nil },
				Compensate: func(context.Context, any) error { order = append(order, "!b"); return nil }},
			{Name: "c", Action: func(context.Context) (any, error) { return "rc", nil },
				Compensate: func(context.Context, any) error { order = append(order, "!c"); return nil }},
		},
	})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensated)
	// c was never reached by the log, so it is not compensated; b then a are.
	assert.Slice(t, order).Equal([]string{"!b", "!a"})

	got, err := store.Load(ctx, transaction.ModeSaga, "crashed")
	assert.Error(t, err).Nil()
	assert.That(t, got.Status).Equal(int(transaction.StatusCompensated))
}

func TestGormStore_TCCRecover(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	// A TCC transaction that crashed after recording the commit decision.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID:      "tx",
		Mode:    transaction.ModeTCC,
		Method:  "Svc.Place",
		Status:  int(tcc.StatusConfirming),
		Done:    []string{"p1"},
		Results: map[string]any{"p1": "r1"},
	})).Nil()

	var confirmed []string
	coord, err := tcc.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	res, err := coord.Recover(ctx, tcc.Transaction{
		ID:     "tx",
		Method: "Svc.Place",
		Participants: []tcc.Participant{
			{Name: "p1",
				Try:     func(context.Context) (any, error) { return "r1", nil },
				Confirm: func(_ context.Context, r any) error { confirmed = append(confirmed, r.(string)); return nil },
				Cancel:  func(context.Context, any) error { return nil }},
		},
	})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(tcc.StatusCommitted)
	assert.Slice(t, confirmed).Equal([]string{"r1"})

	// A committed transaction deletes its log.
	_, err = store.Load(ctx, transaction.ModeTCC, "tx")
	assert.Error(t, err).Is(transaction.ErrLogNotFound)
}
