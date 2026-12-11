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

package transaction_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func act(v any) func(context.Context) (any, error) {
	return func(context.Context) (any, error) { return v, nil }
}

// transientErr is a retryable failure: retry is a whitelist, so a test that
// expects another attempt must return an error that opts in.
type transientErr struct{}

func (transientErr) Error() string   { return "transient" }
func (transientErr) Retryable() bool { return true }

func TestExecute_AllStepsCommit(t *testing.T) {
	var order []string
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()

	saga := transaction.Saga{
		ID: "s1",
		Steps: []transaction.Step{
			{Name: "a", Action: func(context.Context) (any, error) { order = append(order, "a"); return 1, nil },
				Compensate: func(context.Context, any) error { order = append(order, "!a"); return nil }},
			{Name: "b", Action: func(context.Context) (any, error) { order = append(order, "b"); return "two", nil },
				Compensate: func(context.Context, any) error { order = append(order, "!b"); return nil }},
		},
	}

	res, err := coord.Execute(context.Background(), saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCommitted)
	assert.That(t, res.StepResults["a"]).Equal(1)
	assert.That(t, res.StepResults["b"]).Equal("two")
	assert.Slice(t, res.Errors).Empty()
	// No compensation ran, and steps ran in order.
	assert.Slice(t, order).Equal([]string{"a", "b"})
}

func TestExecute_CompensatesInReverseOnFailure(t *testing.T) {
	var order []string
	failB := errutil.Explain(nil, "b failed")
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()

	saga := transaction.Saga{
		ID: "s2",
		Steps: []transaction.Step{
			{Name: "a", Action: func(context.Context) (any, error) { order = append(order, "a"); return "ra", nil },
				Compensate: func(_ context.Context, r any) error { order = append(order, "!a:"+r.(string)); return nil }},
			{Name: "b", Action: func(context.Context) (any, error) { order = append(order, "b"); return "rb", nil },
				Compensate: func(_ context.Context, r any) error { order = append(order, "!b:"+r.(string)); return nil }},
			{Name: "c", Action: func(context.Context) (any, error) { order = append(order, "c"); return nil, failB }},
		},
	}

	res, err := coord.Execute(context.Background(), saga)
	assert.Error(t, err).Is(failB)
	assert.That(t, res.Status).Equal(transaction.StatusCompensated)
	// a and b were compensated in reverse, each with its own action result; c
	// never succeeded so it is not compensated.
	assert.Slice(t, order).Equal([]string{"a", "b", "c", "!b:rb", "!a:ra"})
	// The failing action's error leads the error list.
	assert.That(t, len(res.Errors)).Equal(1)
	assert.That(t, res.Errors[0].Step).Equal("c")
	assert.That(t, res.Errors[0].Phase).Equal(transaction.PhaseAction)
}

func TestExecute_CompensationFailureIsReported(t *testing.T) {
	failComp := errutil.Explain(nil, "restore failed")
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()

	saga := transaction.Saga{
		ID: "s3",
		Steps: []transaction.Step{
			{Name: "a", Action: act("ra"),
				Compensate: func(context.Context, any) error { return failComp }},
			{Name: "b", Action: func(context.Context) (any, error) { return nil, errutil.Explain(nil, "boom") }},
		},
	}

	res, err := coord.Execute(context.Background(), saga)
	assert.Error(t, err).NotNil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensationFailed)
	// One action error (b) + one compensation error (a).
	assert.That(t, len(res.Errors)).Equal(2)
	assert.That(t, res.Errors[1].Step).Equal("a")
	assert.That(t, res.Errors[1].Phase).Equal(transaction.PhaseCompensate)
	assert.Error(t, res.Errors[1].Err).Is(failComp)
}

func TestExecute_IrreversibleStepDuringRollback(t *testing.T) {
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()

	saga := transaction.Saga{
		ID: "s4",
		Steps: []transaction.Step{
			{Name: "a", Action: act("ra")}, // no Compensate -> irreversible
			{Name: "b", Action: func(context.Context) (any, error) { return nil, errutil.Explain(nil, "boom") }},
		},
	}

	res, err := coord.Execute(context.Background(), saga)
	assert.Error(t, err).NotNil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensationFailed)
	assert.That(t, res.Errors[1].Step).Equal("a")
	assert.That(t, res.Errors[1].Phase).Equal(transaction.PhaseCompensate)
}

func TestExecute_RetriesActionUnderPolicy(t *testing.T) {
	attempts := 0
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()

	saga := transaction.Saga{
		ID: "s5",
		Steps: []transaction.Step{
			{
				Name: "flaky",
				// MaxRetries=2 -> up to 3 attempts; succeed on the third.
				Retry: transaction.Retry{MaxRetries: 2},
				Action: func(context.Context) (any, error) {
					attempts++
					if attempts < 3 {
						return nil, transientErr{}
					}
					return "ok", nil
				},
			},
		},
	}

	res, err := coord.Execute(context.Background(), saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCommitted)
	assert.That(t, attempts).Equal(3)
	assert.That(t, res.StepResults["flaky"]).Equal("ok")
}

func TestExecute_StorePersistenceLifecycle(t *testing.T) {
	store := &transaction.MemoryStore{}
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()

	// Committed saga: log is deleted after success.
	ok := transaction.Saga{ID: "done", Steps: []transaction.Step{{Name: "a", Action: act(1)}}}
	_, err = coord.Execute(context.Background(), ok)
	assert.Error(t, err).Nil()
	_, err = store.Load(context.Background(), transaction.ModeSaga, "done")
	assert.Error(t, err).Is(transaction.ErrLogNotFound)

	// Compensated saga: log is kept with the terminal status.
	bad := transaction.Saga{ID: "bad", Steps: []transaction.Step{
		{Name: "a", Action: act(1), Compensate: func(context.Context, any) error { return nil }},
		{Name: "b", Action: func(context.Context) (any, error) { return nil, errutil.Explain(nil, "boom") }},
	}}
	_, err = coord.Execute(context.Background(), bad)
	assert.Error(t, err).NotNil()
	snap, err := store.Load(context.Background(), transaction.ModeSaga, "bad")
	assert.Error(t, err).Nil()
	assert.That(t, snap.Status).Equal(int(transaction.StatusCompensated))
	assert.That(t, snap.ID).Equal("bad")
}

func TestExecute_SpansEveryPhase(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()

	saga := transaction.Saga{ID: "s6", Steps: []transaction.Step{
		{Name: "a", Action: act(1), Compensate: func(context.Context, any) error { return nil }},
		{Name: "b", Action: func(context.Context) (any, error) { return nil, errutil.Explain(nil, "boom") }},
	}}
	_, err = coord.Execute(context.Background(), saga)
	assert.Error(t, err).NotNil()

	// a.Action, b.Action, then a.Compensate — each in its own standard span.
	var names []string
	var failed []bool
	for _, span := range sr.Ended() {
		names = append(names, span.Name())
		failed = append(failed, span.Status().Code == codes.Error)
	}
	assert.Slice(t, names).Equal([]string{"saga.action a", "saga.action b", "saga.compensate a"})
	assert.Slice(t, failed).Equal([]bool{false, true, false})
}

func TestGlobalTransactional_RunsRegisteredSaga(t *testing.T) {
	reg := transaction.NewStepRegistry()
	compensated := false
	reg.Register("OrderService.Place",
		transaction.Step{Name: "a", Action: act("ra"),
			Compensate: func(context.Context, any) error { compensated = true; return nil }},
		transaction.Step{Name: "b", Action: func(context.Context) (any, error) { return nil, errutil.Explain(nil, "boom") }},
	)
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()
	decorator := transaction.GlobalTransactional(coord, reg)

	ctx := transaction.WithSagaID(context.Background(), "order-42")
	// The target must not run: it is replaced by the registered saga.
	targetRan := false
	err = decorator(ctx, "OrderService.Place", func(context.Context) error {
		targetRan = true
		return nil
	})
	assert.Error(t, err).NotNil()
	assert.That(t, targetRan).False()
	assert.That(t, compensated).True()
}

func TestGlobalTransactional_PassthroughWhenUnregistered(t *testing.T) {
	reg := transaction.NewStepRegistry()
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()
	decorator := transaction.GlobalTransactional(coord, reg)

	ran := false
	var v string
	err = decorator(context.Background(), "Unknown.Method", func(context.Context) error {
		ran = true
		v = "target"
		return nil
	})
	assert.Error(t, err).Nil()
	assert.That(t, ran).True()
	assert.That(t, v).Equal("target")
}

func TestSagaIDContextRoundTrip(t *testing.T) {
	_, ok := transaction.SagaIDFromContext(context.Background())
	assert.That(t, ok).False()

	ctx := transaction.WithSagaID(context.Background(), "abc")
	id, ok := transaction.SagaIDFromContext(ctx)
	assert.That(t, ok).True()
	assert.That(t, id).Equal("abc")
}

// spyStore records every log passed to Save, in order, so tests can assert
// the persist timing (the in-flight marker before an Action, its clearing after).
type spyStore struct {
	transaction.MemoryStore
	saves []transaction.Log
}

func (s *spyStore) Save(ctx context.Context, log transaction.Log) error {
	s.saves = append(s.saves, log)
	return s.MemoryStore.Save(ctx, log)
}

func TestExecute_PersistsInProgressBeforeActionThenClears(t *testing.T) {
	store := &spyStore{}
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()

	saga := transaction.Saga{ID: "p1", Method: "Svc.Do", Steps: []transaction.Step{
		{Name: "a", Action: act("ra"), Compensate: func(context.Context, any) error { return nil }},
		{Name: "b", Action: act("rb"), Compensate: func(context.Context, any) error { return nil }},
	}}
	_, err = coord.Execute(context.Background(), saga)
	assert.Error(t, err).Nil()

	// Two steps => four running Saves: intent(a), confirm(a), intent(b), confirm(b).
	assert.That(t, len(store.saves)).Equal(4)
	// Before a's Action: Running, InProgress=a, nothing done.
	assert.That(t, store.saves[0].Status).Equal(int(transaction.StatusRunning))
	assert.That(t, store.saves[0].InProgress).Equal("a")
	assert.That(t, store.saves[0].Method).Equal("Svc.Do")
	assert.Slice(t, store.saves[0].Done).Empty()
	// After a succeeds: InProgress cleared, a folded in.
	assert.That(t, store.saves[1].InProgress).Equal("")
	assert.Slice(t, store.saves[1].Done).Equal([]string{"a"})
	// Before b's Action: b in progress, a already done.
	assert.That(t, store.saves[2].InProgress).Equal("b")
	assert.Slice(t, store.saves[2].Done).Equal([]string{"a"})
	// After b succeeds.
	assert.That(t, store.saves[3].InProgress).Equal("")
	assert.Slice(t, store.saves[3].Done).Equal([]string{"a", "b"})
}

func TestList_ReturnsEveryLogOfTheMode(t *testing.T) {
	store := &transaction.MemoryStore{}
	ctx := context.Background()
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "run", Mode: transaction.ModeSaga, Status: int(transaction.StatusRunning)})).Nil()
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "gone", Mode: transaction.ModeSaga, Status: int(transaction.StatusCompensated)})).Nil()
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "tcc", Mode: transaction.ModeTCC, Status: 0})).Nil()

	logs, err := store.List(ctx, transaction.ModeSaga)
	assert.Error(t, err).Nil()
	assert.That(t, len(logs)).Equal(2)

	// The Store does not interpret Status; the caller filters.
	var running []string
	for _, log := range logs {
		if transaction.Status(log.Status) == transaction.StatusRunning {
			running = append(running, log.ID)
		}
	}
	assert.Slice(t, running).Equal([]string{"run"})
}

func TestRecover_CompensatesInProgressThenCompletedInReverse(t *testing.T) {
	store := &transaction.MemoryStore{}
	ctx := context.Background()
	// A saga that crashed while running step c, having completed a then b.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID:         "r1",
		Mode:       transaction.ModeSaga,
		Method:     "Svc.Do",
		Status:     int(transaction.StatusRunning),
		Done:       []string{"a", "b"},
		InProgress: "c",
		Results:    map[string]any{"a": "ra", "b": "rb"},
	})).Nil()

	var order []string
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	saga := transaction.Saga{ID: "r1", Method: "Svc.Do", Steps: []transaction.Step{
		{Name: "a", Action: act("ra"), Compensate: func(_ context.Context, r any) error { order = append(order, "!a:"+r.(string)); return nil }},
		{Name: "b", Action: act("rb"), Compensate: func(_ context.Context, r any) error { order = append(order, "!b:"+r.(string)); return nil }},
		{Name: "c", Action: act("rc"), Compensate: func(_ context.Context, r any) error {
			// c was in-flight: its result was never recorded, so r is nil.
			order = append(order, "!c:nil")
			assert.That(t, r).Nil()
			return nil
		}},
	}}

	res, err := coord.Recover(ctx, saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensated)
	// In-flight c first, then b, then a (backward recovery).
	assert.Slice(t, order).Equal([]string{"!c:nil", "!b:rb", "!a:ra"})
	// Terminal log kept for inspection.
	snap, err := store.Load(ctx, transaction.ModeSaga, "r1")
	assert.Error(t, err).Nil()
	assert.That(t, snap.Status).Equal(int(transaction.StatusCompensated))
}

func TestRecover_NoLogIsNoOp(t *testing.T) {
	store := &transaction.MemoryStore{}
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	res, err := coord.Recover(context.Background(), transaction.Saga{ID: "missing"})
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCommitted)
}

func TestRecover_TerminalSnapshotIsIdempotent(t *testing.T) {
	store := &transaction.MemoryStore{}
	ctx := context.Background()
	assert.Error(t, store.Save(ctx, transaction.Log{ID: "t1", Mode: transaction.ModeSaga, Status: int(transaction.StatusCompensated)})).Nil()

	compensated := false
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	saga := transaction.Saga{ID: "t1", Steps: []transaction.Step{
		{Name: "a", Action: act("ra"), Compensate: func(context.Context, any) error { compensated = true; return nil }},
	}}
	res, err := coord.Recover(ctx, saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensated)
	// Already terminal: no compensation replayed.
	assert.That(t, compensated).False()
}

func TestRecover_WithoutStoreErrors(t *testing.T) {
	coord, err := transaction.NewCoordinator()
	assert.That(t, err).Nil()
	_, err = coord.Recover(context.Background(), transaction.Saga{ID: "x"})
	assert.Error(t, err).NotNil()
}

// TestExecute_ConcurrentSagasOnSharedStore drives many sagas concurrently
// through one coordinator and store: each must reach its own terminal status
// with its own results, and the shared store must stay race-free.
func TestExecute_ConcurrentSagasOnSharedStore(t *testing.T) {
	store := &transaction.MemoryStore{}
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()

	const n = 16
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			id := "concurrent-" + strconv.Itoa(i)
			gift := "r" + strconv.Itoa(i)
			_, err := coord.Execute(context.Background(), transaction.Saga{
				ID: id,
				Steps: []transaction.Step{
					{Name: "a", Action: func(context.Context) (any, error) { return gift, nil },
						Compensate: func(context.Context, any) error { return nil }},
					{Name: "b", Action: func(context.Context) (any, error) {
						if i%2 == 0 {
							return nil, errutil.Explain(nil, "boom")
						}
						return nil, nil
					}},
				},
			})
			if i%2 == 0 && err == nil {
				t.Errorf("saga %s should have failed", id)
			}
			if i%2 == 1 && err != nil {
				t.Errorf("saga %s should have committed: %v", id, err)
			}
		})
	}
	wg.Wait()

	// Even i: failed + compensated => terminal log kept. Odd i: committed => log deleted.
	logs, err := store.List(context.Background(), transaction.ModeSaga)
	assert.Error(t, err).Nil()
	assert.That(t, len(logs)).Equal(n / 2) // only the failed sagas kept a log
	for i := range n {
		_, err := store.Load(context.Background(), transaction.ModeSaga, "concurrent-"+strconv.Itoa(i))
		if i%2 == 1 {
			assert.Error(t, err).Is(transaction.ErrLogNotFound)
		} else {
			assert.Error(t, err).Nil()
		}
	}
}

// TestMemoryStore_ConcurrentAccess exercises the store's own lock from many
// goroutines across all four operations.
func TestMemoryStore_ConcurrentAccess(t *testing.T) {
	store := &transaction.MemoryStore{}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			id := "s" + strconv.Itoa(i)
			_ = store.Save(context.Background(), transaction.Log{
				ID: id, Mode: transaction.ModeSaga, Status: int(transaction.StatusRunning),
				Done:    []string{"a"},
				Results: map[string]any{"a": 1},
			})
			_, _ = store.Load(context.Background(), transaction.ModeSaga, id)
			_, _ = store.List(context.Background(), transaction.ModeSaga)
			_ = store.Delete(context.Background(), transaction.ModeSaga, id)
		})
	}
	wg.Wait()
}

// TestRecover_CompensationFailureIsTerminalAndIdempotent proves that when
// recovery's compensation fails, the terminal CompensationFailed log makes a
// second Recover a no-op instead of replaying the failed compensation.
func TestRecover_CompensationFailureIsTerminalAndIdempotent(t *testing.T) {
	ctx := context.Background()
	store := &transaction.MemoryStore{}
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID: "f1", Mode: transaction.ModeSaga, Status: int(transaction.StatusRunning),
		Done: []string{"a"}, Results: map[string]any{"a": "ra"},
	})).Nil()

	calls := 0
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Store = store
	}
	assert.That(t, err).Nil()
	saga := transaction.Saga{ID: "f1", Steps: []transaction.Step{
		{Name: "a", Action: act("ra"),
			Compensate: func(context.Context, any) error { calls++; return errutil.Explain(nil, "restore broke") }},
	}}

	res, err := coord.Recover(ctx, saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensationFailed)
	assert.That(t, calls).Equal(1)

	// Second recovery: already terminal, nothing replays.
	res, err = coord.Recover(ctx, saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensationFailed)
	assert.That(t, calls).Equal(1)
}

// TestStepErrorErrorAndUnwrap covers the error plumbing callers rely on with
// errors.Is / errors.As.
func TestStepErrorErrorAndUnwrap(t *testing.T) {
	inner := errutil.Explain(nil, "boom")
	se := &transaction.StepError{Step: "a", Phase: transaction.PhaseCompensate, Err: inner}
	assert.That(t, se.Error()).Equal("transaction: step a Compensate: boom")
	assert.That(t, errors.Is(se, inner)).True()
	var target *transaction.StepError
	assert.That(t, errors.As(se, &target)).True()
	assert.That(t, target.Step).Equal("a")
}

func TestStatusAndPhaseStrings(t *testing.T) {
	assert.That(t, transaction.StatusRunning.String()).Equal("Running")
	assert.That(t, transaction.StatusCompensationFailed.String()).Equal("CompensationFailed")
	assert.That(t, transaction.PhaseAction.String()).Equal("Action")
}

// TestStepRegistry_RegisterCopiesAndLookup proves the registry snapshots the
// slice it is given, so later caller mutations cannot change behaviour.
func TestStepRegistry_RegisterCopiesAndLookup(t *testing.T) {
	reg := transaction.NewStepRegistry()
	steps := []transaction.Step{{Name: "a", Action: act(1)}}
	reg.Register("Svc.Do", steps...)
	steps[0].Name = "mutated"

	got, ok := reg.Lookup("Svc.Do")
	assert.That(t, ok).True()
	assert.That(t, got[0].Name).Equal("a")

	_, ok = reg.Lookup("Other")
	assert.That(t, ok).False()
}

// recordingMetrics captures the family's terminal-outcome events so the metric
// seam is tested without OTel.
type recordingMetrics struct {
	outcomes []string
}

func (o *recordingMetrics) Outcome(_ context.Context, model, status string) {
	o.outcomes = append(o.outcomes, model+":"+status)
}

func TestMetricsObserverSeam(t *testing.T) {
	metrics := &recordingMetrics{}
	coord, err := transaction.NewCoordinator()
	if err == nil {
		coord.Metrics = metrics
	}
	assert.That(t, err).Nil()

	saga := transaction.Saga{ID: "s", Steps: []transaction.Step{
		{Name: "a", Action: act(1), Compensate: func(context.Context, any) error { return nil }},
	}}
	res, err := coord.Execute(context.Background(), saga)
	assert.Error(t, err).Nil()
	assert.That(t, res.Status).Equal(transaction.StatusCommitted)

	assert.Slice(t, metrics.outcomes).Equal([]string{"saga:Committed"})
}
