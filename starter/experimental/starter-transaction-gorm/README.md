# starter-transaction-gorm

[English](README.md) | [中文](README_CN.md)

`starter-transaction-gorm` provides **gorm-backed persistence** for the
[`transaction.Store`](../../../cloud/experimental/transaction) seam. Saga and TCC
share one store, one table and one `(mode, id)` key space, so a Go-Spring
application can recover in-flight instances after a crash.

It is the durability companion of
[`starter-transaction-saga`](../starter-transaction-saga) and
[`starter-transaction-tcc`](../starter-transaction-tcc): the coordinators write
their transaction logs here, and the startup recovery `Runner`s read in-flight
logs back.

It is a **Contributor**-archetype starter (see [DESIGN.md](../../DESIGN.md) §2.3):
it opens no port. Both capability starters register their in-memory default Store
with `gs.OnMissingBean`, so contributing this Store makes that default step
aside — **no business code changes** are needed to turn on crash recovery.

## Install

```bash
go get go-spring.org/starter-transaction-gorm
```

## Quick start

### 1. Import `*gormcore.DB` and this Store

The Store autowires an existing `*gormcore.DB`, so pair it with any gorm-driver
starter (mysql, postgres, sqlserver, clickhouse). With several gorm entries in
the application, set `spring.transaction.gorm.db-ref` to the bean name (the
`spring.gorm.<name>` entry name); with a single database it can be left unset.

```go
import (
    _ "go-spring.org/starter-gorm-mysql"        // provides *gormcore.DB
    _ "go-spring.org/starter-transaction-saga"  // Saga capability
    _ "go-spring.org/starter-transaction-gorm"  // durable Store
)
```

For TCC, swap `starter-transaction-saga` for `starter-transaction-tcc`; both can
be imported together and share the one Store.

### 2. Select this Store

```properties
# Saga
spring.transaction.saga.store=gorm
# TCC (optional)
spring.transaction.tcc.store=gorm
```

Either key registers this Store; one implementation serves all three models.
Construction calls `Migrate(db)` (`db.AutoMigrate(&transactionLogRow{})`) and
fails fast if that is not possible. The table name is pinned to
`transaction_logs`.

An application that chooses the database itself (e.g. AT, whose log database is
picked per call site) can build the same store directly:

```go
if err := tgorm.Migrate(db); err != nil { ... }
gs.Provide(func() transaction.Store { return tgorm.NewGormStore(db) })
```

## Schema

| Column         | Type   | Notes                                           |
| -------------- | ------ | ----------------------------------------------- |
| `id`           | PK     | instance id                                     |
| `mode`         | PK     | `saga` / `tcc` / `at`; composite key with `id`  |
| `method`       | string | rebuild steps/participants via `Registry.Lookup`|
| `status`       | int    | indexed; the model's own enum, not interpreted  |
| `in_progress`  | string | step/participant currently running              |
| `done`         | text   | JSON-encoded `[]string`                         |
| `results`      | text   | JSON-encoded `map[string]any`                   |
| `updated_at`   | time   | last write                                      |

Slice/map fields are stored **JSON-encoded** in text columns, keeping the schema
backend-agnostic (no dialect-specific array/JSON types).

## JSON round-trip caveat

`Step.Action` / `Participant.Try` results are stored as JSON, so on recovery a
value comes back in its JSON form — a number becomes `float64`, a struct becomes
`map[string]any`, and so on, not its original Go type. Instances that must
survive a crash should keep results JSON-friendly (ids, tokens and other scalars)
and not rely on rich Go types in the second phase. The in-progress step is always
recovered with a nil result, so it sidesteps this entirely.

## Configuration

Bound to `${spring.transaction.gorm}`.

| Key | Default | Meaning |
|---|---|---|
| `spring.transaction.saga.store` | (unset) | Must be `gorm` to register this Store for Saga. |
| `spring.transaction.tcc.store` | (unset) | Must be `gorm` to register this Store for TCC. |
| `spring.transaction.gorm.db-ref` | (only bean) | Name of the `*gormcore.DB` bean (the `spring.gorm.<name>` entry name) that stores `transaction_logs`. Optional when exactly one `*gormcore.DB` exists; required when several do. |

The Store injects the `*gormcore.DB` named by `spring.transaction.gorm.db-ref`;
when the key is empty it falls back to by-type injection, which requires the
application to have only one gorm database (several registered without `db-ref`
fail startup with a bean ambiguity listing the candidate names).

## Upgrade note (2026-12)

The former `starter-transaction-saga-gorm` / `starter-transaction-tcc-gorm`
modules were merged into this one. The old `saga_snapshots` / `tcc_snapshots`
tables are **neither read nor migrated**; in-flight logs there will not be
recovered on upgrade. Drop the old tables manually once no instance is in flight.

## License

Apache 2.0. See [LICENSE](../../../LICENSE).
