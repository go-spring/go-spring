# starter-gorm-sqlite Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`) and the runnable [examples/basic/](examples/basic/)
(smoke: `examples/basic/check.sh`, no docker needed). **SQLite and GORM semantics are their own
docs** — driver: [glebarez/sqlite](https://github.com/glebarez/sqlite) (pure-Go, built on
[modernc.org/sqlite](https://gitlab.com/cznic/sqlite); no cgo), ORM: [gorm.io](https://gorm.io/docs/).
Shared wrapper lifecycle, pool/observe/health wiring and per-instance Driver wiring live in
[gormcore](../starter-gorm/USAGE.md) and are not repeated here.

**Activation**: one `*gormcore.DB` bean named `<entry>` (plus a paired `health.Indicator`) per entry
under `spring.gorm` whose `backend` is sqlite. Entries naming another backend are left to their own
starter. Zero entries → the starter registers nothing
and the app starts (`starter_test.go:TestSqliteNotTriggered`). SQLite is in-process: **no TLS block and
no service-discovery path exist for this dialect** (the discovery keys of the shared Common
block are deliberately not bound here — see §3.2).

---

## 1. Complete worked project

A service that keeps a small KV store in a file-backed SQLite database, plus an in-memory
instance for tests. File tree (mirrors [examples/basic/](examples/basic/)):

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
└── check.sh        # copies examples/basic/check.sh
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-gorm-sqlite latest
    gorm.io/gorm                  v1.31.x
)
```

**main.go** (trimmed from `examples/basic/main.go`):

```go
package main

import (
    "context"
    "fmt"

    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    gormcore "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-sqlite"
    "gorm.io/gorm"
)

type Service struct {
    DB *gormcore.DB `autowire:"primary"` // instance "primary" from conf
}

func main() {
    gs.Provide(&Service{}).As[gs.Rooter]()
    smoke.Run(runTest)
}

type greeting struct {
    ID      uint   `gorm:"primaryKey"`
    Message string `gorm:"size:255"`
}

func runTest(ctx context.Context, ts *struct {
    Service *Service `autowire:""`
}) {
    s := ts.Service
    var version string
    if err := s.DB.WithContext(ctx).Raw("SELECT sqlite_version()").Scan(&version).Error; err != nil {
        smoke.Fail("VERSION failed: %v", err)
    }
    if err := s.DB.WithContext(ctx).AutoMigrate(&greeting{}); err != nil {
        smoke.Fail("MIGRATE failed: %v", err)
    }
    g := greeting{Message: "hello"}
    if err := s.DB.WithContext(ctx).Create(&g).Error; err != nil {
        smoke.Fail("CREATE failed: %v", err)
    }
    var loaded greeting
    if err := s.DB.WithContext(ctx).First(&loaded, 1).Error; err != nil {
        smoke.Fail("READ failed: %v", err)
    }
    if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
        return tx.Model(&greeting{}).Where("id = 1").Update("message", "world").Error
    }); err != nil {
        smoke.Fail("TX failed: %v", err)
    }
    if err := s.DB.WithContext(ctx).First(&loaded, 1).Error; err != nil {
        smoke.Fail("TX-READ failed: %v", err)
    }
    fmt.Println("SQLite round trip OK: sqlite_version=", version, "final=", loaded.Message)
}
```

**conf/app.properties** — the full surface actually used (copied from
`examples/basic/conf/app.properties`):

```properties
# In-memory database; each connection opens its own :memory: store, so pin the
# pool to a single connection for a stable in-memory round trip (see §4.1).
spring.gorm.primary.backend=sqlite
spring.gorm.primary.file=:memory:
spring.gorm.primary.journal-mode=wal
spring.gorm.primary.busy-timeout=5000
spring.gorm.primary.foreign-keys=true
spring.gorm.primary.max-open-conns=1

# A file-backed database shows the more typical multi-connection setup.
# spring.gorm.file.backend=sqlite
# spring.gorm.file.file=/tmp/go-spring-example.db
# spring.gorm.file.max-open-conns=8
```

**Verify** (identical in shape to `examples/basic/check.sh`):

```bash
./check.sh          # runs the smoke; prints "SQLite round trip OK: ..." and "SMOKE OK" on success
# or go run . inside examples/basic/ — smoke.Run chdirs to the example source dir and self-asserts
grep "SQLite round trip OK:" smoke.out    # must print; exit code alone is not proof
```

External dependencies: **none** — SQLite is in-process and the driver is pure Go (no cgo,
cross-compiles anywhere). This is the only gorm dialect starter whose smoke test runs
without docker.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-gorm-sqlite
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
        │
gs.Run()
  ├─ OnProperty("spring.gorm") fires only if ≥1 entry exists
  ├─ conf.BindByBackend binds the entries whose backend is this dialect, each → Config (value tags; file/journal-mode pass expr validation)
  ├─ build(): Config → Spec{Dialector: glebarez/sqlite.Open(DSN), Pool,
  │          Service: label.ServiceLabel("gorm:sqlite", c.File)}
  ├─ newClient (injects *outbound.Runtime; picks the Driver by ${driver}): DefaultDriver.CreateClient → gormcore.Open:
  │    gorm.Open → applyPoolSQL (pool knobs) → observe plugin
  │    → governance: ApplyCallbacks replaces the six gorm processors → *DB
  ├─ if ping: startup probe: gormcore.StartupPing (HealthCheck → Ping, bounded by ping-timeout) — after assembly
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close); when health=true
  │    Provide health.Indicator "gorm:sqlite:<name>"
  └─ SIGTERM → DB.Close(): exec.Close → closers (none for sqlite) → pool close
```

No TLS registration (no transport) and no discovery dialer (the "server" is a file path) —
`build` states this explicitly.

### 2.2 One query, layer by layer

`db.WithContext(ctx).First(&g, 1)`:

1. gormcore's `ApplyCallbacks` has *replaced* gorm's `gorm:query` processor with a
   resilience callback. The callback calls the observe plugin's
   `Plugin.Operation(tx, "query")` to build the `chain.Operation` (name,
   `db.system=sqlite`, `db.operation`, SQL and access tag; the plugin dry-runs the
   dialect processor on a session sharing the statement to obtain the SQL,
   `starter-gorm/observe/plugin.go`) and passes it explicitly to `chain.Run`
   (not carried on ctx).
2. the executor is built by `runtime.ExecutorFor` and runs the op under the instance's
   governance policy (timeout / retry / breaker, fault injector when armed).
   `gorm.ErrRecordNotFound` is treated as success so "no rows" never trips the breaker
   (`starter-gorm/resilience/callbacks.go:runGuard`).
3. the original processor executes: pool checkout (SQLite: the single `:memory:` conn, or
   one of N file-backed conns — each conn re-applies the `_pragma` settings from the DSN),
   statement build, rows scan.
4. the outbound observe layer at the outermost position of the executor chain EMITS the
   signals: the call span (SQL included), the call-level `db.client.operation.duration`,
   the attempt-level `db.client.attempt.duration`, `db.client.active_requests`, and one
   access log record (error → Warn; plain success → Info; success with SQL → Debug).
5. the executor wrapper propagates rejections (`ErrCircuitOpen` etc.) onto `tx.Error`.

---

## 3. Per-key behavior reference

Keys under `spring.gorm.<name>.*`. The shared `gormcore.PoolSettings` keys (8: pool
tuning, `ping`/`ping-timeout`, `health`, `slow-threshold`) are in the per-key table of
[gormcore USAGE §3](../starter-gorm/USAGE.md).

### 3.1 SQLite-specific keys (`config.go`)

| Key | Type | Default | Behavior / coupling | Misconfiguration consequence |
|-----|------|---------|---------------------|------------------------------|
| `driver` | string | `""` | Driver bean selected by name; empty = the default `DefaultDriver`. | Naming a missing bean → construction fails. |
| `file` | string | — **required** (expr `$ != ''`) | SQLite path or `:memory:`; sole input to DSN(). | Empty → bind-time expr failure, instance (and app) fails to start. |
| `journal-mode` | string | `wal` | Appended as `_pragma=journal_mode(wal)`. Values: wal/delete/truncate/persist/memory/off (enum validated at bind; SQLite semantics — [pragma docs](https://sqlite.org/pragma.html#pragma_journal_mode)). Empty string omits the pragma entirely (config.go:64). | `memory`/`off` weaken durability; invalid mode → bind-time expr failure. |
| `busy-timeout` | int (ms) | 5000 | `_pragma=busy_timeout(5000)`; concurrent writers wait instead of failing `SQLITE_BUSY`. `0` omits the pragma; a negative value is rejected at bind time. | Too low + concurrent writers → `database is locked` errors at query time, not at boot. |
| `foreign-keys` | bool | true | `_pragma=foreign_keys(1)` when true; **false omits the pragma**, it does not emit `foreign_keys(0)` (config.go:70). ⚠ per-connection: applies to every pool conn via DSN. | Expecting FK enforcement with `foreign-keys=false` → constraints silently not enforced (SQLite default is off). |
| `max-open-conns` (shared pool key) | int | 0 | ⚠ With `file=:memory:` this MUST be `1` — see §4.1. | Missing → intermittent "table not found" / lost writes. |

### 3.2 Removed keys

`service-name`, `scheme`, `discovery` were previously bound via the embedded
`gormcore.Common` but never read by the sqlite `build` — there is no server to discover.
They were **removed** (2026-08): the sqlite Config now embeds only `gormcore.PoolSettings`
(8 keys: pool + `ping`/`ping-timeout` + `health` + `slow-threshold`). Setting them now
binds nothing (conf binds only struct fields; the rest is silently ignored), so they neither
fail nor take effect.

### 3.3 Keys that do not exist for this dialect

`tls.*` — there is no TLS block on the sqlite Config at all (unlike
mysql/postgresql/sqlserver/clickhouse); transport encryption is a filesystem-permissions concern.

---

## 4. Verification & fault drills

### 4.1 Drill: the `:memory:` concurrency trap

Why it exists: with `file=:memory:` every pool connection opens its **own private memory
database** (SQLite semantics, not a driver choice). With `max-open-conns` unset (0 =
unlimited) the AutoMigrate may run on conn A while the insert runs on conn B →
`no such table`.

Demonstrate (same shape as the examples/basic/, which pins `max-open-conns=1` in
`examples/basic/conf/app.properties:3-8`):

```properties
# spring.gorm.primary.max-open-conns=   ← comment this out to reproduce
spring.gorm.primary.file=:memory:
```

```bash
go run .   # intermittently fails "no such table: greetings"
# restore max-open-conns=1:
go run .   # prints "SQLite round trip OK:"
```

Escapes if you need concurrency in memory: a **file** db (`file=/tmp/x.db`, optionally on a
tmpfs), or implement a custom Driver that opens gorm over a hand-written
`file:file::memory:?cache=shared` DSN (the DSN builder does not add `cache=shared` for you).

### 4.2 Verify the wiring

```bash
grep "SQLite round trip OK:" smoke.out     # CRUD + transaction round trip
curl -s :9370/readyz                        # with starter-actuator: gorm:sqlite:<name> folded in
```

Per-query observables (always): the plugin builds each Create/Query/Update/Delete
operation identity; the outbound observe layer at the outermost position of the executor
chain EMITS the span (`db.system=sqlite`, SQL included), the call-level
`db.client.operation.duration`, the attempt-level `db.client.attempt.duration`,
`db.client.active_requests`, and one access log. There is no per-instance switch to turn
observation off.

### 4.3 Drill: busy-timeout under writer contention

Two instances against one file db with `busy-timeout=1`, then a deliberate long write
transaction in one — the other waits ~1 ms then fails `SQLITE_BUSY`. Raise to the default
5000 and retry.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| "no such table" on `:memory:` | pool > 1 conn, each with its own memory db | `max-open-conns=1` (mandatory for `:memory:`). |
| `database is locked` under concurrent writers | `busy-timeout` too low / journal-mode not wal | keep defaults (`busy-timeout=5000`, `journal-mode=wal`). |
| Instance fails to start: expr `$ != ''` | `file` empty/missing | set `file` — it is the only required key. |
| FK constraint not enforced | `foreign-keys=false` (pragma omitted, SQLite default off) | set `true`. |
| Second instance sees none of the first's data | file-backed paths differ / relative path depends on cwd | use absolute paths; the example runs through `smoke.Run`, which chdirs to the example source dir. |
| No db.* spans/metrics/access log | starter-otel not imported | import starter-otel; the observe plugin is always installed, so with providers present every operation declares its identity. |
| Slow-query log entries look odd | `slow-threshold>0` routes GORM's warn-level output through `go-spring.org/log` (TagAppDef) since 2026-08 | output is GORM's one-line text; filter by message if noisy. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 5 value tags (`driver`, `file`, `journal-mode`, `busy-timeout`, `foreign-keys`; shared `PoolSettings` in gormcore USAGE) |
| Required | 1 (`file`) |
| Quickstart external deps | 0 (only gorm dialect starter with none) |
| Dead bound keys | 0 (discovery keys removed 2026-08) |
| "Watch out" entries | 4 |

Design suspects: `foreign-keys=false` *omits* rather than negates the pragma (asymmetric knob); DSN builder
cannot express key-only pragmas or `file::memory:?cache=shared` (documented in
config.go:58-61); the `:memory:`-vs-pool trap is config-invisible — no startup guard
refuses `:memory:` with `max-open-conns != 1`.
