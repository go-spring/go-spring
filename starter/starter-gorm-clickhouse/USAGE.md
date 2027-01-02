# starter-gorm-clickhouse Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `starter_test.go`) and the runnable
examples: [examples/basic/](examples/basic/), [examples/discovery/](examples/discovery/),
[examples/governance/](examples/governance/), [examples/observability/](examples/observability/),
[examples/load/](examples/load/) (docker-gated `check.sh`). **ClickHouse connection semantics are the driver's** —
[ClickHouse/clickhouse-go/v2](https://github.com/ClickHouse/clickhouse-go/v2) via
[gorm.io/driver/clickhouse](https://github.com/go-gorm/clickhouse); GORM semantics are
[gorm's](https://gorm.io/docs/). Shared wrapper lifecycle, pool/observe/health wiring and per-instance
Driver wiring live in [gormcore](../starter-gorm/USAGE.md) and are not repeated here.

**Activation**: one `*gormcore.DB` bean named `<entry>` (plus a paired `health.Indicator`) per entry
under `spring.gorm` whose `backend` is clickhouse. Entries naming another backend are left to their own
starter. Zero entries → the starter
registers nothing (`starter_test.go:TestClickhouseNotTriggered`).

---

## 1. Complete worked project

A direct-dial ClickHouse service (`primary`) running the AutoMigrate (MergeTree) / CRUD / batch
insert smoke; discovery, governance, observability and load each have their own sibling example
(`examples/discovery/`, etc.). File tree (mirrors [examples/basic/](examples/basic/)):

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
├── docker-compose.yml   # from examples/basic/docker-compose.yml (clickhouse-server:24)
└── check.sh             # from examples/basic/check.sh
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/cloud                 v0.0.0
    go-spring.org/spring                v1.3.4
    go-spring.org/starter-gorm          v0.0.0
    go-spring.org/starter-gorm-clickhouse v0.0.0
)
```

**main.go** (trimmed from `examples/basic/main.go`) — note the ClickHouse-specific modeling:

```go
package main

import (
    "context"
    "fmt"

    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    gormcore "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-clickhouse"
)

// ClickHouse does NOT enforce unique indexes like an OLTP engine — no
// `uniqueIndex` here. An explicit engine is required for AutoMigrate.
type KV struct {
    ID    uint64 `gorm:"primaryKey"`
    Key   string `gorm:"column:kkey"`
    Value string `gorm:"column:vvalue"`
}

func (KV) TableName() string { return "kv" }

type Service struct {
    DB *gormcore.DB `autowire:"primary"`
}

func main() {
    gs.Provide(&Service{}).As[gs.Rooter]()

    smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
    Service *Service `autowire:""`
}) {
    clickhouseCRUD(ts.Service.DB)
}

func clickhouseCRUD(db *gormcore.DB) {
    var version string
    if err := db.Raw("SELECT version()").Scan(&version).Error; err != nil {
        smoke.Fail("query version: %v", err)
    }
    if err := db.Migrator().DropTable(&KV{}); err != nil {
        smoke.Fail("drop table: %v", err)
    }
    if err := db.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&KV{}); err != nil {
        smoke.Fail("auto migrate: %v", err)
    }
    if err := db.Create(&KV{ID: 1, Key: "key", Value: "value"}).Error; err != nil {
        smoke.Fail("create: %v", err)
    }
    var got KV
    if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
        smoke.Fail("first: %v", err)
    }
    batch := []KV{
        {ID: 2, Key: "k2", Value: "v2"},
        {ID: 3, Key: "k3", Value: "v3"},
    }
    if err := db.Create(&batch).Error; err != nil {
        smoke.Fail("batch create: %v", err)
    }
    var count int64
    if err := db.Model(&KV{}).Count(&count).Error; err != nil {
        smoke.Fail("count: %v", err)
    }
    fmt.Printf("gorm-clickhouse: version=%s count=%d (AutoMigrate/CRUD/Batch OK)\n", version, count)
}
```

**conf/app.properties** (copied from `examples/basic/conf/app.properties`):

```properties
spring.gorm.primary.backend=clickhouse
spring.gorm.primary.user=default
spring.gorm.primary.password=
spring.gorm.primary.addr=127.0.0.1:9000        # native protocol port
spring.gorm.primary.db=default
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms
# TLS (off here; smoke server is plaintext). To enable a secure native connection:
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.insecure-skip-verify=false
# spring.gorm.primary.tls.ca-file=/path/ca.pem
# spring.gorm.primary.tls.cert-file=/path/client-cert.pem   # mTLS supported
# spring.gorm.primary.tls.key-file=/path/client-key.pem
```

**docker-compose.yml** — ClickHouse 24 with both ports and a healthcheck:

```yaml
services:
  clickhouse:
    image: clickhouse/clickhouse-server:24
    ports: ["127.0.0.1:9000:9000", "127.0.0.1:8123:8123"]
    ulimits: { nofile: { soft: 262144, hard: 262144 } }
    healthcheck:
      test: ["CMD-SHELL", "wget --spider -q localhost:8123/ping || exit 1"]
      interval: 3s
      retries: 60
```

**Verify**:

```bash
./check.sh                                # starts compose + runs the smoke (self-asserts, prints SMOKE OK)
# or: docker compose up -d && go run .    # prints "gorm-clickhouse: version=... count=3 (... OK)" and "SMOKE OK"
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-gorm-clickhouse
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
gs.Run()
  ├─ conf.BindByBackend binds the entries whose backend is this dialect, one Config per <entry>,
  │    then Config.Validate runs (one of addr or service-name must be set)
  ├─ newClient (injects *outbound.Runtime; picks Driver by ${driver}) → DefaultDriver.CreateClient:
  │    build(ctx, c, runtime)
  │    ├─ useDiscovery = runtime.UsesDiscovery(c.ServiceName)
  │    ├─ useNative = useDiscovery || TLS.Enabled
  │    │    native: ch.Options{Addr, Auth, Dial/ReadTimeout}
  │    │      + opts.TLS = security.BuildClient()          (when TLS on)
  │    │      + seed = first live endpoint; Addr = [seed]  (when discovery)
  │    │      + DialContext carries the round's connect budget; with discovery+TLS it performs the
  │    │        handshake via tls.Dialer
  │    │      + OpenEndpoint(addr): Options copy with Addr=[addr] → ch.OpenDB
  │    │      → clickhouse.New(Config{Conn: ch.OpenDB(opts), SkipInitializeWithVersion: true})
  │    └─ plain path: clickhouse.New(Config{DSN, SkipInitializeWithVersion: true}) (no TLS, no discovery)
  │    gormcore.Open: gorm.Open → applyPoolSQL (pool knobs) → observe plugin
  │      (db.system=clickhouse) + resilience callbacks (service label
  │      "gorm:clickhouse:<service-name|addr>") → *DB bean, named <entry>
  ├─ if ping: startup probe: gormcore.StartupPing (HealthCheck → Ping, bounded by ping-timeout)
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close); when health=true
  │    Provide health.Indicator "gorm:clickhouse:<name>"
  └─ SIGTERM → DB.Close(): exec.Close (plus txExec.Close for discovery entries) → closers → close every endpoint pool
```

Why two paths (source comment in `build`): the URL-style DSN can express neither a
custom `*tls.Config` nor a discovery-backed dialer — so either forces the native
`ch.OpenDB` construction; otherwise the plain DSN path stays.

### 2.2 Discovery addressing — one pool per endpoint

`database/sql` decides by itself which physical connection a statement uses, so a single
pool cannot honour a per-round address. With `service-name` set, `build` resolves the
first live endpoint as the SEED, opens gorm over it without connecting at construction
(gorm's automatic ping is disabled and the driver's `SELECT version()` probe is skipped),
and hands gormcore an `OpenEndpoint(addr)` opener: an `Options` copy
with `Addr = [addr]` fed to `ch.OpenDB`. The governance executor picks a peer for every
round and the routing `gorm.ConnPool` executes the statement on that peer's own `*sql.DB`
— a retry re-picks, a republished endpoint set is followed, and departed pools are
reclaimed. `ch.Options.DialContext` no longer selects anything; it only carries the
round's connect budget onto the dial — and with discovery+TLS it performs the handshake
via `tls.Dialer` (clickhouse-go prefers `DialContext` over `Options.TLS` when both are set).

With `service-name` set, the configured `addr` is never dialed — `addr`/`service-name`
are validated at bind time by `Validate`; an `addr` left alongside a routing
`service-name` is ignored with a warning (the family-wide rule, `discovery.Addressing`), so
the examples/discovery/'s discovery instance sets none. In mesh mode the configured Addr is used as-is
(sidecar owns discovery+LB), though TLS may still force the native path.

### 2.3 One query, layer by layer

`db.WithContext(ctx).Raw("SELECT version()").Scan(&v)`:

1. gormcore's `ApplyCallbacks` has replaced the `gorm:raw` processor with a resilience
   callback. The callback calls the observe plugin's `Plugin.Operation(tx, "raw")` to build the
   `chain.Operation` (name, `db.system=clickhouse`, `db.operation`, SQL and access tag; the
   plugin dry-runs the dialect processor on a session sharing the statement to obtain the SQL)
   and passes it explicitly to `chain.Run` (not carried on ctx).
2. the executor chain built by `runtime.ExecutorFor` runs the op: governance
   timeout/retry/breaker, plus the fault injector when armed; `gorm.ErrRecordNotFound` = success.
3. the original processor: the routing ConnPool selects the round's endpoint pool →
   native protocol handshake (TLS if `opts.TLS` set or discovery+TLS `DialContext`) → query.
4. the outbound observe layer at the outermost position of the executor chain EMITS the
   signals: the call span (db.system=clickhouse), call-level
   `db.client.operation.duration`, attempt-level `db.client.attempt.duration`,
   `db.client.active_requests`, and the one access log (error → Warn; plain success → Info;
   success with SQL → Debug).

---

## 3. Per-key behavior reference

Keys under `spring.gorm.<name>.*`. Shared keys are in the per-key table of
[gormcore USAGE §3](../starter-gorm/USAGE.md).

### 3.1 Connection keys (`config.go`)

| Key | Type | Default | Behavior / coupling | Misconfiguration consequence |
|-----|------|---------|---------------------|------------------------------|
| `driver` | string | `""` | Picks the `Driver` bean by name; empty = the default `DefaultDriver`. | Naming a missing bean → construction fails. |
| `addr` | string | "" | host:port of the **native** protocol (typically 9000 — not the HTTP 8123 port). ⚠ One of `addr`/`service-name` mandatory (binding validation). | HTTP port → handshake garbage / connection failure on the first query (or the startup probe with `ping=true`). Both empty → "one of addr or service-name must be set". |
| `user` | string | "default" | DSN userinfo / `ch.Auth.Username`. | Wrong user → auth error on the first query (or the startup probe with `ping=true`). |
| `password` | string | "" | DSN userinfo / `ch.Auth.Password`. | — |
| `db` | string | "default" | DSN path / `ch.Auth.Database`. | Unknown db → connection failure on the first query (or the startup probe with `ping=true`). |
| `dial-timeout` | duration | 0 | DSN `dial_timeout=2s` (Go duration string, not truncated) / `ch.Options.DialTimeout`. A negative value is rejected at bind time. | Too low → dial timeouts on cold clusters. |
| `read-timeout` | duration | 0 | DSN `read_timeout=30s` / `ch.Options.ReadTimeout`. ⚠ Long analytical queries need this generous or unset. A negative value is rejected at bind time. | Too low → big SELECTs aborted mid-read. |

### 3.2 TLS block (`tls.*`, shared security.TLSConfig, config.go:52)

Unlike sqlserver (DSN params), ClickHouse TLS is a real `*tls.Config`: enabling it **switches
the starter to the native driver path** (`useNative`, starter.go:157) and sets
`opts.TLS = c.TLS.BuildClient()` — **no `secure_connection` / `https` DSN parameter is ever
emitted**. All six keys are live here:

| Key | Default | Behavior |
|-----|---------|----------|
| `tls.enabled` | false | On → native path + `opts.TLS`. An unreadable `ca-file` fails the build *before* any dial (starter_test.go pins this). |
| `tls.ca-file` | "" | Root CA bundle for server verification (`RootCAs`). |
| `tls.cert-file` + `tls.key-file` | "" | Client key pair — **mTLS is expressible** for this dialect (security `Build()` loads both). |
| `tls.server-name` | "" | Overrides the name checked against the server cert — useful when dialing by IP; when unset it is inferred from the dialed address host. |
| `tls.insecure-skip-verify` | false | Dev-only escape hatch. |

### 3.3 Discovery keys (from Common)

`service-name` (activates the resolver dialer), `scheme`, `discovery` (backend bean name; required for discovery routing) — see gormcore's per-key table. ⚠ With `service-name` set, `addr` is unused — the
seed endpoint resolves `opts.Addr`; an `addr` set anyway is ignored with a warning.

### 3.4 Dialect gotchas (ClickHouse is OLAP)

- No multi-statement transactions — `db.Transaction(...)` is not the tool; batch writes +
  async engine semantics are ([docs](https://clickhouse.com/docs)).
- No unique-index enforcement; `uniqueIndex` tags are decorative (examples/basic/ omits them).
- `AutoMigrate` needs an engine: pass `gorm:table_options` (e.g. `ENGINE=MergeTree
  ORDER BY (id)`), as examples/basic/ does.

---

## 4. Verification & fault drills

### 4.1 Drill: TLS on/off

1. Baseline: run §1 as-is (plaintext 9000) — round trip OK.
2. Enable TLS without a TLS-enabled server:

```properties
spring.gorm.primary.tls.enabled=true
```

3. `go run .` → the native-path handshake hangs/fails on the **first query** (with
   `ping=true` the startup probe fails within `ping-timeout`) — proving TLS took effect
   (native path) rather than silently no-op'ing.
4. Against a TLS-enabled server (`docker run ... clickhouse/clickhouse-server:24` with
   `clickhouse-server-config` TLS, port 9440): set `addr=<host>:9440`, `tls.enabled=true`,
   plus `tls.ca-file`/`tls.server-name`; round trip returns. Add `cert-file`+`key-file` to
   require mTLS (all six keys live on this dialect).
5. Flip `tls.enabled=false` + `addr` back — plain DSN path reconnects (this also exercises
   the dual-path switch, §2.1).

### 4.2 Verify discovery addressing

The examples/discovery/'s `discovery` instance sets no `addr`; the smoke prints
`discovery: clickhouse resolved via backend -> version=...` and
`discovery switch: endpoint republished ... gorm followed live`, proving the address came
from the backend and a republished endpoint is followed by the next statement. Scale the
backend endpoint and watch subsequent governed rounds land on it — every round picks a peer
and runs on that endpoint's pool.

### 4.3 Resilience hot-reload drill (examples/governance/)

The example reads `conf/{timeoutretry,breaker,ratelimit}.properties` through three
`source.FileSource` beans and verifies timeout/retry, breaker and rate-limit hot reload by
rewriting the rule files while the app runs:

```bash
./check.sh                                   # starts compose + runs the smoke (self-asserts, prints SMOKE OK)
# or: cd examples/governance && docker compose up -d && go run .
```

The smoke first makes the slow query (`SELECT sleep(0.5)`) fail with
`ErrCallTimeout`/`DeadlineExceeded` under a 20ms timeout rule, then trips a threshold-1
breaker so the next call fast-fails with `ErrCircuitOpen`, and finally pushes a
rate-limit=2 rule that rejects part of a burst with `ErrRateLimited`; every change takes
effect by rewriting `conf/*.properties`, with no restart. (`examples/load/` is a separate
load-test example; its op stays a pure `SELECT 1` read — the reason is noted in its
`load/main.go` comment.)

### 4.4 Observability (examples/observability/)

`examples/observability/` imports `starter-otel` + `starter-actuator` with
`spring.observability.trace.exporter=stdout` and `spring.observability.metrics.port=0`; the
actuator serves `/metrics` on `127.0.0.1:9370`. The smoke runs one Create (with the
MergeTree table engine) and self-asserts, printing `observability OK: db metrics + pool stats ...`:
`/metrics` carries
`db_client_operation_duration_seconds_count{db_system="clickhouse",db_operation="create"}`,
stdout carries the span with `db.system=clickhouse`, and the output includes the
`_app_gorm_access` access log.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|------|--------------|------|
| Startup fails: "one of addr or service-name must be set" | both empty | set one (binding validation). |
| Handshake garbage / immediate query failure | `addr` points at HTTP port 8123, not native 9000 | use the native port. |
| Connection fails right after enabling TLS (startup probe with `ping=true`, first query otherwise) | server not TLS-enabled on that port | §4.1: use 9440 + tls keys, or disable. |
| Big analytical queries abort mid-read | `read-timeout` too low | raise or leave 0. |
| `AutoMigrate` fails (missing ENGINE) | ClickHouse requires a table engine | `Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)")`. |
| Transaction code errors / no effect | ClickHouse has no multi-statement tx | batch writes; see dialect gotchas §3.4. |
| Duplicate rows despite uniqueIndex tag | uniqueIndex not enforced by ClickHouse | dedupe at write/model level. |
| Discovery instance never connects | backend label mismatch / service unregistered | check the bean name vs the `discovery` key. |
| TLS works but cert hostname mismatch | dialing by IP (`tls.server-name` unset infers the dialed address host) | set `tls.server-name` (live on this dialect). |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 8 value tags (7 connection keys + the `tls` block; 6 keys inside it; shared keys in gormcore USAGE) |
| Required | 0 hard (`addr`-or-`service-name` guarded by `Validate` at bind time) |
| Quickstart external deps | 1 (ClickHouse, docker) |
| Dead bound keys | 0 |
| "Watch out" entries | 5 |

Design suspects: dual construction paths (DSN vs native) mean TLS/discovery behavior
diverges from the DSN-only dialects — invisible in config. "Dummy `addr` still populates
`opts.Addr` on the discovery path" was closed 2026-12-17 — the discovery arm fills `opts.Addr`
from the seed endpoint, so examples/discovery/ sets no `addr`; `read-timeout` parses to a Go
duration on both paths, so its semantics are the same.
