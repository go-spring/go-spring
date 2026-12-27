# starter-transaction-tcc

[English](README.md) | [中文](README_CN.md)

> The project has been officially released, welcome to use!

`starter-transaction-tcc` contributes the **TCC (Try / Confirm / Cancel)**
distributed-transaction capability defined in
[`go-spring.org/cloud/experimental/transaction/tcc`](../../../cloud/experimental/transaction/tcc) to a
Go-Spring application — a single-process equivalent of Seata TCC, with no TC.

To join participants in other processes under a real TC, use [starter-transaction-seata](../starter-transaction-seata) (and its `-gorm` sibling for AT datasources); the two do not mix — a context carries either this coordinator's XID or Seata's.

A **Contributor**-archetype starter (see [DESIGN.md](../../DESIGN.md) §2.3):
it opens no port and starts no server, only registers beans.

## TCC vs. Saga — which one?

Go-Spring ships two distributed-transaction patterns; pick by consistency need:

| | **Saga** (`starter-transaction-saga`) | **TCC** (`starter-transaction-tcc`) |
|---|---|---|
| Forward step | takes real effect immediately | **reserves** a resource (tentative, invisible as committed) |
| On failure | compensating business function undoes the effect | second phase **cancels** the reservation |
| Isolation | none — an undone value is briefly visible | reservation is not business-visible between Try and Confirm |
| Best for | long, cross-service flows (MQ, HTTP, cache) | short, strongly-consistent flows (freeze balance / hold stock) |

Reach for TCC when a resource must be *held* between the try and the commit;
reach for Saga when each step's effect is real and undone by compensation.

## Installation

```bash
go get go-spring.org/starter-transaction-tcc
```

## Quick Start

### 1. Import the starter

```go
import _ "go-spring.org/starter-transaction-tcc"
```

The container now holds four beans:

- a `tcc.Coordinator` — the in-process orchestrator;
- a `*tcc.ParticipantRegistry` — where you declare each method's participants;
- a `transaction.Store` — the shared in-memory default log, replaceable by a
  durable Store
  (see below);
- a `gs.Runner` — the startup recovery scan over that Store (a no-op with the
  in-memory default; see the durability note below).

### 2. Define participants

Each participant splits its work into three **idempotent** phases. `Try` reserves
the resource and returns a token; `Confirm` commits the reservation; `Cancel`
releases it. All three are required.

```go
reserveStock := tcc.Participant{
    Name:    "ReserveStock",
    Try:     func(ctx context.Context) (any, error) { return stock.reserve(txID, qty) },
    Confirm: func(ctx context.Context, tried any) error { return stock.commit(txID) },
    Cancel:  func(ctx context.Context, tried any) error { return stock.release(txID) },
}
```

### 3. Run a transaction

Inject the coordinator and execute directly:

```go
type OrderService struct {
    Coord tcc.Coordinator `autowire:""`
}

func (s *OrderService) Place(ctx context.Context, txID string) (tcc.Result, error) {
    return s.Coord.Execute(ctx, tcc.Transaction{
        ID:           txID,
        Participants: []tcc.Participant{reserveStock, freezeBalance},
    })
}
```

The coordinator tries every participant in order. If all succeed it confirms
them all; if any `Try` fails it cancels the tried ones in reverse. See
[examples/basic/main.go](examples/basic/main.go) for a runnable stock + balance demo
covering both the commit and rollback paths.

### 4. Or declare it as `@GlobalTransactional`

Register participants under a method name and wrap the call with `GlobalTCC`
chain — the no-reflection equivalent of `@GlobalTransactional(TCC)`:

```go
func RegisterOrder(reg *tcc.ParticipantRegistry) {
    reg.Register("OrderService.Place",
        tcc.Participant{Name: "reserve-stock", Try: reserveStock, Confirm: confirmStock, Cancel: cancelStock},
        tcc.Participant{Name: "freeze-balance", Try: freezeBalance, Confirm: confirmBalance, Cancel: cancelBalance},
    )
}

place := tcc.GlobalTCC(coord, reg)
// err := place(ctx, "OrderService.Place", func(ctx context.Context) error { ... })
```

Set the transaction id at the edge with `tcc.WithTransactionID(ctx, id)` so it
aligns with your idempotency key.

## Participant obligations

Because a crash can interrupt any phase and recovery replays the second phase,
your participants must handle the three classic TCC hazards — this starter
cannot enforce them across process boundaries:

- **Idempotence** — `Confirm`/`Cancel` may be called more than once; the second
  call must be a no-op.
- **Empty rollback** — `Cancel` may run for a participant whose `Try` never
  recorded a result (its value is then `nil`); it must do nothing in that case.
- **Anti-hanging** — a delayed `Try` arriving after a `Cancel` must not
  re-reserve. Keying reservations by the transaction id lets you detect this.

## Configuration

Bound under `${spring.transaction.tcc}` (shared with Saga under the
`spring.transaction` capability namespace).

| Key | Default | Description |
|---|---|---|
| `spring.transaction.tcc.enabled` | `true` | Turn the starter's beans on/off. |
| `spring.transaction.tcc.recover-on-start` | `true` | Scan the Store at startup and drive interrupted transactions to their decided outcome. |

## Crash recovery

By default the TCC log is kept **in memory only** — enough for the common
single-process case and for tests, but not crash-recoverable. When
`recover-on-start` is true, a `gs.Runner` scans the shared `transaction.Store` at
startup and, for each interrupted transaction, **confirms** it forward if a commit
decision was recorded or **cancels** it backward otherwise. Recovery rebuilds the
participants from the `ParticipantRegistry` keyed by the persisted method name,
so you MUST register participants at wiring time (bean construction), not from a
custom `Runner`.

To make recovery meaningful, import
[`starter-transaction-gorm`](../starter-transaction-gorm) and set
`spring.transaction.tcc.store=gorm`. It contributes one durable
`transaction.Store` shared with Saga; because the in-memory default is registered
with `gs.OnMissingBean`, it steps aside. You may also contribute your own
`transaction.Store` bean.

## License

Apache 2.0. See [LICENSE](../../../LICENSE).

## Design Notes

* **Confirm is post-commit.** A `Confirm` failure does not surface on the
  top-level error return (reserved for `Try` failures); it is reported through
  `StatusConfirmFailed` and `Result.Errors`.
* **A malformed participant fails fast.** All three phases must be non-nil and
  participant names must be unique; both are validated before any side effect,
  at `Execute` entry.
* **Recovery is decision-log-driven.** The commit decision (`Confirming`) is
  persisted *before* Confirm runs; on restart, `Confirming` resumes forward
  Confirm, `Trying`/`Cancelling` run backward Cancel, and a terminal or absent
  record is an idempotent no-op.
* **A durable Store must return every non-terminal transaction** from `Pending`
  — TCC has more in-flight statuses (`Trying`/`Confirming`/`Cancelling`) than
  Saga's `Running`-only scan.
