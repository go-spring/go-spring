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

package tcc

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/testing/assert"
)

// tracer records the order and phase of every participant call, so tests can
// assert the exact TCC protocol drove the participants.
type tracer struct{ calls []string }

func (tr *tracer) mark(s string) { tr.calls = append(tr.calls, s) }

// okParticipant builds a well-formed participant that records its calls.
func okParticipant(tr *tracer, name string) Participant {
	return Participant{
		Name:    name,
		Try:     func(context.Context) (any, error) { tr.mark("try:" + name); return "tok:" + name, nil },
		Confirm: func(_ context.Context, v any) error { tr.mark("confirm:" + name + ":" + toStr(v)); return nil },
		Cancel:  func(_ context.Context, v any) error { tr.mark("cancel:" + name + ":" + toStr(v)); return nil },
	}
}

func toStr(v any) string {
	if v == nil {
		return "<nil>"
	}
	return v.(string)
}

// transientErr is a retryable failure: retry is a whitelist, so a test that
// expects another attempt must return an error that opts in.
type transientErr struct{}

func (transientErr) Error() string   { return "transient" }
func (transientErr) Retryable() bool { return true }

func TestExecute_CommitsWhenAllTrySucceed(t *testing.T) {
	tr := &tracer{}
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	res, err := coord.Execute(context.Background(), Transaction{
		ID:           "tx-1",
		Participants: []Participant{okParticipant(tr, "a"), okParticipant(tr, "b")},
	})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusCommitted)
	// Try both in order, then confirm both in order — no cancels.
	assert.Slice(t, tr.calls).Equal([]string{"try:a", "try:b", "confirm:a:tok:a", "confirm:b:tok:b"})
	assert.That(t, res.TryResults["a"]).Equal("tok:a")
}

func TestExecute_CancelsTriedWhenATryFails(t *testing.T) {
	tr := &tracer{}
	failing := Participant{
		Name:    "b",
		Try:     func(context.Context) (any, error) { tr.mark("try:b"); return nil, errutil.Explain(nil, "boom") },
		Confirm: func(context.Context, any) error { return nil },
		Cancel:  func(_ context.Context, v any) error { tr.mark("cancel:b:" + toStr(v)); return nil },
	}
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	res, err := coord.Execute(context.Background(), Transaction{
		ID:           "tx-2",
		Participants: []Participant{okParticipant(tr, "a"), failing},
	})
	assert.Error(t, err).Matches("boom")
	assert.That(t, res.Status).Equal(StatusCancelled)
	// a tried, b tried (failed), then only the successfully-tried a is cancelled.
	assert.Slice(t, tr.calls).Equal([]string{"try:a", "try:b", "cancel:a:tok:a"})
	assert.That(t, res.Errors[0].Phase).Equal(PhaseTry)
}

func TestExecute_RejectsMissingPhaseBeforeSideEffect(t *testing.T) {
	tried := false
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	res, err := coord.Execute(context.Background(), Transaction{
		ID: "tx-3",
		Participants: []Participant{{
			Name: "a",
			Try:  func(context.Context) (any, error) { tried = true; return nil, nil },
			// Confirm/Cancel deliberately nil.
		}},
	})
	assert.Error(t, err).Matches("must define Try, Confirm and Cancel")
	assert.That(t, res.Status).Equal(StatusCancelFailed)
	assert.That(t, tried).False() // validated before any Try ran
}

func TestExecute_ConfirmFailureIsSurfaced(t *testing.T) {
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	res, err := coord.Execute(context.Background(), Transaction{
		ID: "tx-4",
		Participants: []Participant{{
			Name:    "a",
			Try:     func(context.Context) (any, error) { return "t", nil },
			Confirm: func(context.Context, any) error { return errutil.Explain(nil, "confirm-broke") },
			Cancel:  func(context.Context, any) error { return nil },
		}},
	})
	// A confirm failure is not a try error, so Execute returns nil error but a
	// non-committed status carrying the failure.
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusConfirmFailed)
	assert.That(t, res.Errors[0].Phase).Equal(PhaseConfirm)
}

func TestRecover_ConfirmsForwardWhenDecisionWasCommit(t *testing.T) {
	ctx := context.Background()
	store := &transaction.MemoryStore{}
	// A transaction that crashed after recording the commit decision.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID:      "tx-5",
		Mode:    transaction.ModeTCC,
		Method:  "OrderService.Place",
		Status:  int(StatusConfirming),
		Done:    []string{"a", "b"},
		Results: map[string]any{"a": "tok:a", "b": "tok:b"},
	})).Nil()

	tr := &tracer{}
	coord, err := NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	res, err := coord.Recover(ctx, Transaction{
		ID:           "tx-5",
		Method:       "OrderService.Place",
		Participants: []Participant{okParticipant(tr, "a"), okParticipant(tr, "b")},
	})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusCommitted)
	assert.Slice(t, tr.calls).Equal([]string{"confirm:a:tok:a", "confirm:b:tok:b"})
	// Committed transactions delete their log.
	_, loadErr := store.Load(ctx, transaction.ModeTCC, "tx-5")
	assert.Error(t, loadErr).Matches("not found")
}

func TestRecover_CancelsBackwardWhenNoCommitDecision(t *testing.T) {
	ctx := context.Background()
	store := &transaction.MemoryStore{}
	// Crashed mid-Try: a done, b in flight, no commit decision.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID:         "tx-6",
		Mode:       transaction.ModeTCC,
		Method:     "OrderService.Place",
		Status:     int(StatusTrying),
		Done:       []string{"a"},
		InProgress: "b",
		Results:    map[string]any{"a": "tok:a"},
	})).Nil()

	tr := &tracer{}
	coord, err := NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	res, err := coord.Recover(ctx, Transaction{
		ID:           "tx-6",
		Method:       "OrderService.Place",
		Participants: []Participant{okParticipant(tr, "a"), okParticipant(tr, "b")},
	})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusCancelled)
	// In-flight b cancelled first (empty rollback, nil result), then a in reverse.
	assert.Slice(t, tr.calls).Equal([]string{"cancel:b:<nil>", "cancel:a:tok:a"})
}

func TestRecover_NoOpWhenTerminalOrMissing(t *testing.T) {
	ctx := context.Background()
	store := &transaction.MemoryStore{}
	coord, err := NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()

	// Missing log => treated as committed no-op.
	res, err := coord.Recover(ctx, Transaction{ID: "gone",
		Participants: []Participant{okParticipant(&tracer{}, "a")}})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusCommitted)

	// Already-terminal log => reported without acting.
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "tx-7", Mode: transaction.ModeTCC, Status: int(StatusCancelled)})).Nil()
	res, err = coord.Recover(ctx, Transaction{ID: "tx-7",
		Participants: []Participant{okParticipant(&tracer{}, "a")}})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusCancelled)
}

func TestRecover_RequiresStore(t *testing.T) {
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	_, err = coord.Recover(context.Background(), Transaction{ID: "x",
		Participants: []Participant{okParticipant(&tracer{}, "a")}})
	assert.Error(t, err).Matches("requires a Store")
}

func TestStatusIsTerminal(t *testing.T) {
	assert.That(t, StatusTrying.IsTerminal()).False()
	assert.That(t, StatusConfirming.IsTerminal()).False()
	assert.That(t, StatusCancelling.IsTerminal()).False()
	assert.That(t, StatusCommitted.IsTerminal()).True()
	assert.That(t, StatusCancelled.IsTerminal()).True()
	assert.That(t, StatusConfirmFailed.IsTerminal()).True()
	assert.That(t, StatusCancelFailed.IsTerminal()).True()
}

func TestStatusString(t *testing.T) {
	assert.That(t, StatusTrying.String()).Equal("Trying")
	assert.That(t, StatusCommitted.String()).Equal("Committed")
	assert.That(t, StatusCancelFailed.String()).Equal("CancelFailed")
	assert.That(t, PhaseConfirm.String()).Equal("Confirm")
}

// TestExecute_ConfirmRetriedUnderPolicy proves a transient Confirm failure is
// retried under the participant's policy and can still commit — the retry path
// TCC recovery depends on (Confirm must be idempotent because it is retried).
func TestExecute_ConfirmRetriedUnderPolicy(t *testing.T) {
	attempts := 0
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	res, err := coord.Execute(context.Background(), Transaction{
		ID: "tx-r1",
		Participants: []Participant{{
			Name:  "a",
			Try:   func(context.Context) (any, error) { return "t", nil },
			Retry: Retry{MaxRetries: 1},
			Confirm: func(context.Context, any) error {
				attempts++
				if attempts == 1 {
					return transientErr{}
				}
				return nil
			},
			Cancel: func(context.Context, any) error { return nil },
		}},
	})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusCommitted)
	assert.That(t, attempts).Equal(2)
}

// TestExecute_CancelRetriedUnderPolicy is the rollback mirror: a transient
// Cancel failure is retried, so the transaction still reaches StatusCancelled.
func TestExecute_CancelRetriedUnderPolicy(t *testing.T) {
	cancels := 0
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	res, err := coord.Execute(context.Background(), Transaction{
		ID: "tx-r2",
		Participants: []Participant{{
			Name:    "a",
			Try:     func(context.Context) (any, error) { return "t", nil },
			Retry:   Retry{MaxRetries: 1},
			Confirm: func(context.Context, any) error { return nil },
			Cancel: func(context.Context, any) error {
				cancels++
				if cancels == 1 {
					return transientErr{}
				}
				return nil
			},
		}, {
			Name:    "b",
			Try:     func(context.Context) (any, error) { return nil, errutil.Explain(nil, "boom") },
			Confirm: func(context.Context, any) error { return nil },
			Cancel:  func(context.Context, any) error { return nil },
		}},
	})
	assert.Error(t, err).Matches("boom")
	assert.That(t, res.Status).Equal(StatusCancelled)
	assert.That(t, cancels).Equal(2)
}

func TestExecute_RejectsDuplicateParticipantNames(t *testing.T) {
	coord, err := NewCoordinator()
	assert.That(t, err).Nil()
	_, err = coord.Execute(context.Background(), Transaction{
		ID:           "tx-dup",
		Participants: []Participant{okParticipant(&tracer{}, "a"), okParticipant(&tracer{}, "a")},
	})
	assert.Error(t, err).Matches("duplicate participant name")
}

// TestExecute_ConcurrentTransactions drives many transactions concurrently
// through one coordinator and store, so the shared log writes stay race-free
// and every transaction reaches its own terminal status.
func TestExecute_ConcurrentTransactions(t *testing.T) {
	store := &transaction.MemoryStore{}
	coord, err := NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()

	const n = 16
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			_, _ = coord.Execute(context.Background(), Transaction{
				ID: "concurrent-" + strconv.Itoa(i),
				Participants: []Participant{{
					Name:    "a",
					Try:     func(context.Context) (any, error) { return nil, nil },
					Confirm: func(context.Context, any) error { return nil },
					Cancel:  func(context.Context, any) error { return nil },
				}},
			})
		})
	}
	wg.Wait()

	logs, err := store.List(context.Background(), transaction.ModeTCC)
	assert.Error(t, err).Nil()
	assert.That(t, len(logs)).Equal(0) // all committed, logs deleted
}

// TestRecover_ConfirmFailedIsTerminal proves a confirm that keeps failing during
// recovery leaves a terminal log, so a second Recover does not replay it.
func TestRecover_ConfirmFailedIsTerminal(t *testing.T) {
	ctx := context.Background()
	store := &transaction.MemoryStore{}
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID: "tx-cf", Mode: transaction.ModeTCC, Status: int(StatusConfirming),
		Done: []string{"a"}, Results: map[string]any{"a": "tok"},
	})).Nil()

	confirms := 0
	coord, err := NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	tx := Transaction{ID: "tx-cf", Participants: []Participant{{
		Name:    "a",
		Try:     func(context.Context) (any, error) { return "tok", nil },
		Confirm: func(context.Context, any) error { confirms++; return errutil.Explain(nil, "still down") },
		Cancel:  func(context.Context, any) error { return nil },
	}}}

	res, err := coord.Recover(ctx, tx)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusConfirmFailed)
	assert.That(t, confirms).Equal(1)

	res, err = coord.Recover(ctx, tx)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(StatusConfirmFailed)
	assert.That(t, confirms).Equal(1) // terminal: not replayed
}
