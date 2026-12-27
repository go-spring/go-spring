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

package main

import (
	"context"
	"fmt"
	"sync"

	"go-spring.org/cloud/experimental/transaction/tcc"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-transaction-tcc"
	"go-spring.org/stdlib/errutil"
)

// ----------------------------------------------------------------------------
// Two toy TCC resources: a stock ledger and an account balance. Each keeps an
// `available` pool and a per-transaction `frozen` reservation. Try moves value
// into frozen (reserved but not yet business-visible as spent); Confirm drops
// the frozen amount (the spend is final); Cancel returns it to available. This
// is the reserve/commit/release shape TCC exists for — the reserved value is
// never seen as committed by other readers between Try and Confirm.
// ----------------------------------------------------------------------------

type ledger struct {
	mu        sync.Mutex
	available int
	frozen    map[string]int // keyed by transaction id, so Cancel is idempotent
}

func newLedger(initial int) *ledger { return &ledger{available: initial, frozen: map[string]int{}} }

// try reserves n, failing if there is not enough available. Keying by txID makes
// a repeated try a no-op (anti-hanging) rather than a double reservation.
func (l *ledger) try(txID string, n int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, done := l.frozen[txID]; done {
		return nil
	}
	if l.available < n {
		return errutil.Explain(nil, "insufficient")
	}
	l.available -= n
	l.frozen[txID] = n
	return nil
}

// confirm finalizes the reservation: the frozen amount is simply dropped.
// Idempotent — a missing reservation means it was already confirmed.
func (l *ledger) confirm(txID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.frozen, txID)
	return nil
}

// cancel returns the reserved amount to available. Idempotent and safe as an
// empty rollback: a missing reservation (Try never ran or already cancelled)
// does nothing.
func (l *ledger) cancel(txID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n, ok := l.frozen[txID]; ok {
		l.available += n
		delete(l.frozen, txID)
	}
	return nil
}

func (l *ledger) snapshot() (available, frozen int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, n := range l.frozen {
		frozen += n
	}
	return l.available, frozen
}

// ----------------------------------------------------------------------------
// Order service: places an order by reserving stock and balance in one TCC
// transaction driven by the coordinator the starter contributes.
// ----------------------------------------------------------------------------

// orderMethod is the logical method name the participants are registered under.
// Execute records it on the transaction log so crash recovery can rebuild the
// participants from the registry by name.
const orderMethod = "OrderService.place"

// orderIntent carries the per-call amounts into the registered participants:
// the registry holds one participant set per method, while the self-test places
// orders with different quantities.
type orderIntent struct{ qty, cost int }

type orderIntentKey struct{}

func intentFrom(ctx context.Context) orderIntent {
	it, _ := ctx.Value(orderIntentKey{}).(orderIntent)
	return it
}

// txidFrom reads the transaction id Execute's context carries into each phase.
func txidFrom(ctx context.Context) string {
	id, _ := tcc.TransactionIDFromContext(ctx)
	return id
}

// reservationFrom prefers the token Try returned — the reservation key — so a
// recovery Confirm/Cancel (whose context carries no transaction id) still keys
// the same reservation.
func reservationFrom(ctx context.Context, tried any) string {
	if id, ok := tried.(string); ok && id != "" {
		return id
	}
	return txidFrom(ctx)
}

type OrderService struct {
	Coord tcc.Coordinator          `autowire:""`
	Reg   *tcc.ParticipantRegistry `autowire:""`

	stock   *ledger
	balance *ledger
}

// newOrderService registers the method's participants at wiring time: the
// startup recovery Runner looks them up in the registry by the persisted Method.
func newOrderService(reg *tcc.ParticipantRegistry) *OrderService {
	s := &OrderService{stock: newLedger(10), balance: newLedger(100)}
	reg.Register(orderMethod,
		tcc.Participant{
			Name: "ReserveStock",
			Try: func(ctx context.Context) (any, error) {
				id := txidFrom(ctx)
				return id, s.stock.try(id, intentFrom(ctx).qty)
			},
			Confirm: func(ctx context.Context, tried any) error { return s.stock.confirm(reservationFrom(ctx, tried)) },
			Cancel:  func(ctx context.Context, tried any) error { return s.stock.cancel(reservationFrom(ctx, tried)) },
		},
		tcc.Participant{
			Name: "FreezeBalance",
			Try: func(ctx context.Context) (any, error) {
				id := txidFrom(ctx)
				return id, s.balance.try(id, intentFrom(ctx).cost)
			},
			Confirm: func(ctx context.Context, tried any) error { return s.balance.confirm(reservationFrom(ctx, tried)) },
			Cancel:  func(ctx context.Context, tried any) error { return s.balance.cancel(reservationFrom(ctx, tried)) },
		},
	)
	return s
}

// place runs a two-participant TCC transaction: reserve `qty` stock and freeze
// `cost` balance. If either Try fails, the coordinator cancels whatever was
// tried, leaving both ledgers untouched.
func (s *OrderService) place(ctx context.Context, txID string, qty, cost int) (tcc.Result, error) {
	parts, ok := s.Reg.Lookup(orderMethod)
	if !ok {
		return tcc.Result{}, errutil.Explain(nil, "tcc: method %q is not registered", orderMethod)
	}
	ctx = tcc.WithTransactionID(ctx, txID)
	ctx = context.WithValue(ctx, orderIntentKey{}, orderIntent{qty: qty, cost: cost})
	return s.Coord.Execute(ctx, tcc.Transaction{
		ID:           txID,
		Method:       orderMethod,
		Participants: parts,
	})
}

func main() {
	gs.Provide(newOrderService).As[gs.Rooter]()

	smoke.Run(runTest)
}

// runTest exercises the commit and rollback paths and asserts the ledgers end in
// the states the TCC protocol guarantees; returning is what stops the app. Any
// deviation exits non-zero so check.sh fails.
func runTest(ctx context.Context, ts *struct {
	Svc          *OrderService `autowire:""`
	ActuatorAddr string        `value:"${spring.actuator.addr}"`
}) {
	s := ts.Svc

	// Path 1 — commit: 3 stock + 60 balance both fit, so both confirm. The
	// reserved amounts are finalized: available drops, nothing stays frozen.
	res, err := s.place(ctx, "order-commit", 3, 60)
	if err != nil || res.Status != tcc.StatusCommitted {
		smoke.Fail("commit path: err=%v, status=%v", err, res.Status)
	}
	if a, f := s.stock.snapshot(); a != 7 || f != 0 {
		smoke.Fail("commit path stock: available=%d frozen=%d, want 7/0", a, f)
	}
	if a, f := s.balance.snapshot(); a != 40 || f != 0 {
		smoke.Fail("commit path balance: available=%d frozen=%d, want 40/0", a, f)
	}
	fmt.Println("commit path OK:", res.Status)

	// Path 2 — rollback: 2 stock fits but 999 balance does not, so ReserveStock's
	// Try succeeds, FreezeBalance's Try fails, and the coordinator cancels the
	// stock reservation. Both ledgers must be exactly as they were after path 1.
	res, err = s.place(ctx, "order-rollback", 2, 999)
	if err == nil || res.Status != tcc.StatusCancelled {
		smoke.Fail("rollback path: err=%v, status=%v", err, res.Status)
	}
	if a, f := s.stock.snapshot(); a != 7 || f != 0 {
		smoke.Fail("rollback path stock: available=%d frozen=%d, want 7/0 (reservation released)", a, f)
	}
	if a, f := s.balance.snapshot(); a != 40 || f != 0 {
		smoke.Fail("rollback path balance: available=%d frozen=%d, want 40/0", a, f)
	}
	fmt.Println("rollback path OK:", res.Status, "-", res.Errors[0].Error())
	verifyObservability(ts.ActuatorAddr)

}
