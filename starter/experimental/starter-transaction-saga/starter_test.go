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

package StarterTransactionSaga

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/experimental/transaction"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

func TestCoordinator_DrivesSagaWithoutTracer(t *testing.T) {
	// With no TracerProvider installed the otel global is a no-op; the span
	// helpers must still return a usable context and an end func that records the
	// outcome without panicking — exercised here through a real compensation path.
	coord := transaction.NewCoordinator()

	compensated := false
	res, err := coord.Execute(context.Background(), transaction.Saga{
		ID: "order-1",
		Steps: []transaction.Step{
			{Name: "a", Action: func(context.Context) (any, error) { return "ra", nil },
				Compensate: func(context.Context, any) error { compensated = true; return nil }},
			{Name: "b", Action: func(context.Context) (any, error) { return nil, errors.New("boom") }},
		},
	})
	assert.Error(t, err).NotNil()
	assert.That(t, res.Status).Equal(transaction.StatusCompensated)
	assert.That(t, compensated).True()
}

func TestRecoveryRunner_CompensatesPendingSaga(t *testing.T) {
	ctx := context.Background()
	store := &transaction.MemoryStore{}
	// A saga interrupted while running step b, after completing a.
	assert.Error(t, store.Save(ctx, transaction.Log{
		ID:         "order-1",
		Mode:       transaction.ModeSaga,
		Method:     "OrderService.Place",
		Status:     int(transaction.StatusRunning),
		Done:       []string{"a"},
		InProgress: "b",
		Results:    map[string]any{"a": "ra"},
	})).Nil()

	reg := transaction.NewStepRegistry()
	var order []string
	reg.Register("OrderService.Place",
		transaction.Step{Name: "a", Action: func(context.Context) (any, error) { return "ra", nil },
			Compensate: func(context.Context, any) error { order = append(order, "!a"); return nil }},
		transaction.Step{Name: "b", Action: func(context.Context) (any, error) { return "rb", nil },
			Compensate: func(context.Context, any) error { order = append(order, "!b"); return nil }},
	)

	coord := transaction.NewCoordinator()
	coord.Store = store
	r := &recoveryRunner{
		Store:    store,
		Registry: reg,
		Coord:    coord,
	}
	assert.Error(t, r.Run(ctx)).Nil()
	// In-flight b compensated first, then completed a.
	assert.Slice(t, order).Equal([]string{"!b", "!a"})
	snap, err := store.Load(ctx, transaction.ModeSaga, "order-1")
	assert.Error(t, err).Nil()
	assert.That(t, snap.Status).Equal(int(transaction.StatusCompensated))
}

func TestRecoveryRunner_NoOpWhenNothingPending(t *testing.T) {
	coord := transaction.NewCoordinator()
	coord.Store = &transaction.MemoryStore{}
	r := &recoveryRunner{
		Store:    &transaction.MemoryStore{},
		Registry: transaction.NewStepRegistry(),
		Coord:    coord,
	}
	assert.Error(t, r.Run(context.Background())).Nil()
}

// TestCoordinatorIsWiredThroughTheContainer runs the registration through the
// container: the coordinator takes the startup context in its first slot and
// the bound configuration in its second, over the default in-memory Store.
func TestCoordinatorIsWiredThroughTheContainer(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.transaction.saga.enabled", "true")
	}).RunTest(t, func(ts *struct {
		Coord transaction.Coordinator `autowire:"transaction-saga.coordinator"`
	}) {
		if ts.Coord == nil {
			t.Fatal("coordinator bean transaction-saga.coordinator is missing")
		}
	})
}
