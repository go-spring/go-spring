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

package at

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/stdlib/testing/assert"
)

func loadLog(t *testing.T, store *transaction.MemoryStore, xid string) transaction.Log {
	t.Helper()
	entry, err := store.Load(context.Background(), transaction.ModeAT, xid)
	if err != nil {
		t.Fatalf("load %s: %v", xid, err)
	}
	return entry
}

// TestStoreTracksBranchesAndDecision pins the log's shape: a begun transaction
// records its registered branches, and a commit persists the decision and the
// terminal state.
func TestStoreTracksBranchesAndDecision(t *testing.T) {
	store := &transaction.MemoryStore{}
	c := NewCoordinator()
	c.Store = store
	ctx, xid := c.Begin(context.Background())
	b := &fakeBranch{id: "db1"}
	assert.Error(t, c.Register(ctx, xid, b)).Nil()

	entry := loadLog(t, store, xid)
	assert.That(t, entry.Mode).Equal(transaction.ModeAT)
	assert.That(t, Status(entry.Status)).Equal(StatusBegun)
	assert.That(t, entry.Done).Equal([]string{"db1"})

	assert.Error(t, c.Commit(ctx, xid)).Nil()
	entry = loadLog(t, store, xid)
	assert.That(t, Status(entry.Status)).Equal(StatusCommitted)
	assert.That(t, b.commits).Equal(1)
}

// TestRecoverRollsBackUndecided pins the undecided rule: a transaction with no
// recorded decision is rolled back, and a second scan is a no-op.
func TestRecoverRollsBackUndecided(t *testing.T) {
	store := &transaction.MemoryStore{}
	c := NewCoordinator()
	c.Store = store
	ctx, xid := c.Begin(context.Background())
	b := &fakeBranch{id: "db1"}
	assert.Error(t, c.Register(ctx, xid, b)).Nil()
	c.Enroll(b)

	// Simulate a crash: no Commit/Rollback runs, only the started log exists.
	_, err := c.Recover(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, b.rollbacks).Equal(1)
	assert.That(t, b.commits).Equal(0)
	assert.That(t, Status(loadLog(t, store, xid).Status)).Equal(StatusRolledBack)

	// The terminal log is skipped by a second scan.
	_, err = c.Recover(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, b.rollbacks).Equal(1)
}

// TestRecoverCommitsDecided pins decision replay: a persisted commit decision
// re-runs the commit, not the rollback.
func TestRecoverCommitsDecided(t *testing.T) {
	store := &transaction.MemoryStore{}
	b := &fakeBranch{id: "db1"}
	assert.Error(t, store.Save(context.Background(), transaction.Log{
		ID: "xid-1", Mode: transaction.ModeAT, Status: int(StatusCommitting), Done: []string{"db1"},
	})).Nil()

	c := NewCoordinator()
	c.Store = store
	c.Enroll(b)
	_, err := c.Recover(context.Background())
	assert.Error(t, err).Nil()

	assert.That(t, b.commits).Equal(1)
	assert.That(t, b.rollbacks).Equal(0)
	assert.That(t, Status(loadLog(t, store, "xid-1").Status)).Equal(StatusCommitted)
}

// TestRecoverRetriesFailedCommit pins the failed states: a commit that failed to
// drop its undo logs is retried on the next scan.
func TestRecoverRetriesFailedCommit(t *testing.T) {
	store := &transaction.MemoryStore{}
	b := &fakeBranch{id: "db1", commitErr: errors.New("commit failed")}
	assert.Error(t, store.Save(context.Background(), transaction.Log{
		ID: "xid-1", Mode: transaction.ModeAT, Status: int(StatusCommitFailed), Done: []string{"db1"},
	})).Nil()

	c := NewCoordinator()
	c.Store = store
	c.Enroll(b)
	res, err := c.Recover(context.Background())
	assert.Error(t, err).Matches("commit")
	assert.That(t, b.commits).Equal(1)
	// The decision is kept so a later scan can retry, and reported so a
	// resource-side scan does not roll back the committed transaction's undo
	// logs.
	assert.That(t, Status(loadLog(t, store, "xid-1").Status)).Equal(StatusCommitFailed)
	assert.That(t, res.LogRead).True()
	assert.That(t, res.CommitDecided).Equal([]string{"xid-1"})
}

// TestRecoverWithoutStoreIsNoop pins the optional seam: no store, nothing to
// scan.
func TestRecoverWithoutStoreIsNoop(t *testing.T) {
	c := NewCoordinator()
	res, err := c.Recover(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, res.LogRead).True()
	assert.That(t, len(res.CommitDecided)).Equal(0)
}

// failingListStore fails every List, as an unreachable store would.
type failingListStore struct{ transaction.MemoryStore }

func (s *failingListStore) List(context.Context, transaction.Mode) ([]transaction.Log, error) {
	return nil, errors.New("store down")
}

// TestRecoverListFailureReportsUnreadable pins the unreadable-log signal: when
// the store cannot be listed a commit decision may exist unseen, so LogRead is
// false and a resource-side scan must not infer rollback.
func TestRecoverListFailureReportsUnreadable(t *testing.T) {
	c := NewCoordinator()
	c.Store = &failingListStore{}
	res, err := c.Recover(context.Background())
	assert.Error(t, err).Matches("list transaction logs failed")
	assert.That(t, res.LogRead).False()
}
