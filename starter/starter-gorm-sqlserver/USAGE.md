# starter-gorm-sqlserver Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `starter_test.go`) and the runnable
examples: [examples/basic/](examples/basic/), [examples/discovery/](examples/discovery/),
[examples/governance/](examples/governance/), [examples/observability/](examples/observability/),
[examples/load/](examples/load/) (docker-gated `check.sh`). **SQL Server connection semantics are the driver's** —
[microsoft/go-mssqldb](https://github.com/microsoft/go-mssqldb) (via
[gorm.io/driver/sqlserver](https://gorm.io/docs/connecting_to_the_database#SQL-Server));
GORM semantics are [gorm's](https://gorm.io/docs/). Shared wrapper lifecycle, pool/observe/
health wiring and per-instance Driver wiring live in [gormcore](../starter-gorm/USAGE.md) and are
not repeated here.

**Activation**: one `*gormcore.DB` bean named `<entry>` (plus a paired `health.Indicator`) per entry
under `spring.gorm` whose `backend` is sqlserver. Entries naming another backend are left to their own
starter. Zero entries → the starter registers
nothing (`starter_test.go:TestSqlserverNotTriggered`).

---

## 1. Complete worked project

A service with a direct-dial SQL Server instance (`primary`) running the AutoMigrate/CRUD/transaction
smoke; discovery, governance, observability and load each have their own sibling example
(`examples/discovery/`, etc.). File tree (mirrors [examples/basic/](examples/basic/)):

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
├── docker-compose.yml   # from examples/basic/docker-compose.yml
└── check.sh             # from examples/basic/check.sh
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/cloud                 v0.0.0
    go-spring.org/spring                v1.3.4
    go-spring.org/starter-gorm          v0.0.0
    go-spring.org/starter-gorm-sqlserver v0.0.0
    gorm.io/gorm                        v1.31.2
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
    _ "go-spring.org/starter-gorm-sqlserver"
    "gorm.io/gorm"
)

// `key`/`value` are reserved words in SQL Server — remap the columns.
type KV struct {
    ID    uint   `gorm:"primaryKey"`
    Key   string `gorm:"column:kkey;size:64;uniqueIndex"`
    Value string `gorm:"column:vvalue;size:255"`
}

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
    sqlserverCRUD(ts.Service.DB)
}

func sqlserverCRUD(db *gormcore.DB) {
    var version string
    if err := db.Raw("SELECT @@VERSION").Scan(&version).Error; err != nil {
        smoke.Fail("query version: %v", err)
    }
    if err := db.Migrator().DropTable(&KV{}); err != nil {
        smoke.Fail("drop table: %v", err)
    }
    if err := db.AutoMigrate(&KV{}); err != nil {
        smoke.Fail("auto migrate: %v", err)
    }
    if err := db.Create(&KV{Key: "key", Value: "value"}).Error; err != nil {
        smoke.Fail("create: %v", err)
    }
    var got KV
    if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
        smoke.Fail("first: %v", err)
    }
    if err := db.Transaction(func(tx *gorm.DB) error {
        return tx.Model(&KV{}).Where("kkey = ?", "key").Update("vvalue", "value2").Error
    }); err != nil {
        smoke.Fail("transaction: %v", err)
    }
    var updated KV
    if err := db.First(&updated, "kkey = ?", "key").Error; err != nil {
        smoke.Fail("first (post-tx): %v", err)
    }
    fmt.Printf("gorm-sqlserver: kv=%s (AutoMigrate/CRUD/Transaction OK)\n", updated.Value)
}
```

**conf/app.properties** (copied from `examples/basic/conf/app.properties`):

```properties
spring.gorm.primary.backend=sqlserver
spring.gorm.primary.user=sa
spring.gorm.primary.password=Str0ng!Passw0rd
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=1433
spring.gorm.primary.db=master
# pool / ping / slow log
spring.gorm.primary.dial-timeout=5s
spring.gorm.primary.connect-timeout=10s
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms
# TLS (off here). To enable encryption:
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.insecure-skip-verify=true
# spring.gorm.primary.tls.ca-file=/path/server-cert.pem
```

**docker-compose.yml** — SQL Server 2022 with a healthcheck (startup is slow; the port
opens well before the server can serve queries):

```yaml
services:
  sqlserver:
    image: mcr.microsoft.com/mssql/server:2022-latest
    ports: ["127.0.0.1:1433:1433"]
    environment: { ACCEPT_EULA: "Y", MSSQL_SA_PASSWORD: "Str0ng!Passw0rd" }
    healthcheck:
      test: ["CMD-SHELL", >-
        /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "Str0ng!Passw0rd" -No -Q "SELECT 1"
        || /opt/mssql-tools/bin/sqlcmd -S localhost -U sa -P "Str0ng!Passw0rd" -Q "SELECT 1"]
      interval: 5s
      retries: 40
      start_period: 30s
```

**Verify**:

```bash
./check.sh                                # starts compose + runs the smoke (self-asserts, prints SMOKE OK)
# or: docker compose up -d && go run .    # prints "gorm-sqlserver: kv=value2 (... OK)" and "SMOKE OK"
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-gorm-sqlserver
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
gs.Run()
  ├─ conf.BindByBackend binds the entries whose backend is this dialect, one Config per <entry>,
  │    then Config.Validate runs (host or service-name must be set; tls.cert-file/key-file rejected at bind)
  ├─ newClient (injects *outbound.Runtime; picks Driver by ${driver}) → DefaultDriver.CreateClient:
  │    build(ctx, c, runtime)
  │    ├─ discovery path: Common.NewPickPool calls runtime.DiscoveryResolver and
  │    │    runtime.LoadBalance.Chain(resolver, service); seed = first live endpoint; msdsn.Parse(seed DSN)
  │    │    → mssql.NewConnectorConfig; Dialer only carries the round's connect budget
  │    │    → sqlserver.New(Config{Conn: sql.OpenDB(connector)})
  │    │    → OpenEndpoint(addr): msdsn.Config copy, Host/Port swapped, new connector + sql.OpenDB
  │    │      (ServerName defaults to the endpoint host when tls.server-name is unset)
  │    └─ plain path: sqlserver.Open(DSN)
  │    gormcore.Open: gorm.Open → applyPoolSQL (pool knobs) → observe plugin
  │      (db.system=microsoft.sql_server) + resilience callbacks (service label
  │      "gorm:sqlserver:<service-name|host>") → *DB bean, named <entry>
  ├─ if ping: startup probe: gormcore.StartupPing (HealthCheck → Ping, bounded by ping-timeout)
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close); when health=true
  │    Provide health.Indicator "gorm:sqlserver:<name>"
  ├─ run; every governed round routes to the picked endpoint's own pool
  └─ SIGTERM → DB.Close(): exec.Close (plus txExec.Close for discovery entries) → closers → close every endpoint pool
```

### 2.2 Discovery addressing — one pool per endpoint

`database/sql` decides by itself which physical connection a statement uses, so a single
pool cannot honour a per-round address. With `service-name` set, `build` resolves the first
live endpoint as the SEED, opens gorm over it, and hands gormcore an `OpenEndpoint(addr)`
opener: an `msdsn.Config` copy with `Host`/`Port` swapped, fed to
`mssql.NewConnectorConfig` + `sql.OpenDB`. The governance executor picks a peer per round
and the routing `gorm.ConnPool` executes on that peer's own `*sql.DB` — a retry re-picks, a
republished endpoint set is followed, departed pools are reclaimed. The Connector's
`Dialer` no longer selects anything; it only carries the round's connect budget.

Consequence: with `service-name` set, the configured `host`/`port` are never dialed — the
discovery arm fills host/port from the seed endpoint before `msdsn.Parse`, so the
examples/discovery/'s discovery instance sets no `host`/`port`; a host set anyway is ignored
with a warning. In mesh mode (`Runtime.UsesDiscovery` returns false) the configured Host is
used as-is — the sidecar owns discovery+LB.

### 2.3 One query, layer by layer

`db.WithContext(ctx).Raw("SELECT @@VERSION").Scan(&v)`:

1. gormcore's `ApplyCallbacks` has replaced the `gorm:raw` processor with a resilience
   callback. The callback calls the observe plugin's `Plugin.Operation(tx, "raw")` to build the
   `chain.Operation` (name, `db.system=microsoft.sql_server`, `db.operation`, SQL and access
   tag; the plugin dry-runs the dialect processor on a session sharing the statement to obtain
   the SQL) and passes it explicitly to `chain.Run` (not carried on ctx).
2. the executor chain built by `runtime.ExecutorFor` runs the op: governance
   timeout/retry/breaker, plus the fault injector when armed; `gorm.ErrRecordNotFound` = success.
3. the original processor: the routing ConnPool selects the round's endpoint pool →
   TDS login (encrypt per DSN, §3.2) → query.
4. the outbound observe layer at the outermost position of the executor chain EMITS the
   signals: the call span (db.system=microsoft.sql_server), call-level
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
| `user` | string | — | **Required** (expr `$ != ''`), query-escaped into the DSN userinfo. | Empty → bind-time expr failure. |
| `password` | string | "" | Optional (no expr), query-escaped into the DSN userinfo. | Auth failure on the first query (or the startup probe). |
| `host` | string | "" | Dialed when no `service-name`. ⚠ One of `host`/`service-name` is mandatory (binding validation). | Both empty → instance fails fast with "one of host or service-name must be set". |
| `port` | string | 1433 | String, appended after `:`. | Wrong port → connection failure on the first query (or the startup probe with `ping=true`, bounded by `ping-timeout`). |
| `db` | string | — | **Required** (expr `$ != ''`), DSN `database=` parameter. | Empty → bind-time expr failure. |
| `dial-timeout` | duration | 0 | → DSN `dial+timeout=<seconds>` (integer seconds; sub-second values **round up** to 1s — truncation to 0 would mean "no timeout"). 0 = driver default. A negative value is rejected at bind time. | Too low → intermittent dial timeouts on loaded networks. |
| `connect-timeout` | duration | 0 | → DSN `connection+timeout=<seconds>` (same round-up rule). 0 = driver default. SQL Server has no DSN read/write timeout — per-op deadlines go through `WithContext` + governance. A negative value is rejected at bind time. | Too low → login timeouts under load. |

### 3.2 TLS block (`tls.*`, the shared `security.TLSConfig`, mapped to DSN parameters)

The mapping is onto **DSN parameters**, not a `*tls.Config`. The shared block's
`cert-file`/`key-file` have no slot in the DSN, so setting them fails at config bind time
instead of being silently ignored:

| Key | Default | Maps to | Note |
|-----|---------|---------|------|
| `tls.enabled` | false | `encrypt=true` | Off → no `encrypt` param emitted; the go-mssqldb default applies (see [its docs](https://github.com/microsoft/go-mssqldb#connection-parameters)). |
| `tls.insecure-skip-verify` | false | `TrustServerCertificate=true` | Only emitted when `encrypt=true` (nested under Enabled, config.go:88-90). |
| `tls.ca-file` | "" | `certificate=<url-escaped path>` | A PEM server certificate path; verified by `starter_test.go` (`certificate=%2Fca.pem`); unreadable fails `msdsn.Parse` at build time. |
| `tls.server-name` | "" | `hostNameInCertificate=<url-escaped name>` | The name checked against the server certificate (`tls.Config.ServerName`). When unset it defaults to the endpoint host (configured `host`, or each endpoint's host in discovery mode); set it when dialing by IP or when the resolved address is not the name in the certificate. |
`tls.cert-file` and `tls.key-file` exist on the shared block but the sqlserver DSN cannot express them; setting them fails at bind time (`Config.Validate`). mTLS needs a custom connector.

### 3.3 Discovery keys (from Common)

`service-name` (activates the resolver dialer), `scheme`, `discovery` (backend bean name; required for discovery routing) — see gormcore's per-key table. ⚠ When `service-name` is set, `host`/`port` do not take part: the discovery
arm fills them from the seed endpoint before parsing the DSN; a `host` set anyway is ignored with a warning, so the examples/discovery/ sets none.

---

## 4. Verification & fault drills

### 4.1 Drill: TLS handshake failure (encrypt against a plaintext/untrusted server)

1. Start the compose SQL Server (its self-signed cert is untrusted by your host).
2. Enable encryption without trusting it:

```properties
spring.gorm.primary.tls.enabled=true
```

3. `go run .` → the first query fails with a TLS trust error (with `ping=true` the startup probe fails within `ping-timeout`)
   (certificate signed by unknown authority).
4. Add trust (either fixes it):

```properties
spring.gorm.primary.tls.insecure-skip-verify=true   # dev only
# or: tls.ca-file=/path/to/server-cert.pem
```

5. Flip `tls.enabled=false` again — plain TDS reconnects. This drills both directions of
   the encrypt mapping.

### 4.2 Verify discovery addressing

The examples/discovery/'s `discovery` instance sets no `host`/`port` — the seed endpoint fills
them; the smoke prints `discovery: sqlserver resolved via backend -> version OK` and
`discovery switch: endpoint republished ... gorm followed live`, proving the dialed address
came from the backend and a republished endpoint is followed by the next statement.
With a live backend, scale the service and watch new pool connections land on the new
endpoint — every governed round picks a peer and runs on that endpoint's pool.

### 4.3 Resilience hot-reload drill (examples/governance/)

The example reads `conf/{timeoutretry,breaker,ratelimit}.properties` through three
`source.FileSource` beans and verifies timeout/retry, breaker and rate-limit hot reload by
rewriting the rule files while the app runs:

```bash
./check.sh                                   # starts compose + runs the smoke (self-asserts, prints SMOKE OK)
# or: cd examples/governance && docker compose up -d && go run .
```

The smoke first makes the slow query (`WAITFOR DELAY '0:00:00.5'`) fail with
`ErrCallTimeout`/`DeadlineExceeded` under a 20ms timeout rule, then trips a threshold-1
breaker so the next call fast-fails with `ErrCircuitOpen`, and finally pushes a rate-limit=2
rule that rejects part of a burst with `ErrRateLimited`; every change takes effect by
rewriting `conf/*.properties`, with no restart.

### 4.4 Observability (examples/observability/)

`examples/observability/` imports `starter-otel` + `starter-actuator` with
`spring.observability.trace.exporter=stdout` and `spring.observability.metrics.port=0`; the
actuator serves `/metrics` on `127.0.0.1:9370`. The smoke runs one create and self-asserts,
printing `observability OK: db metrics + pool stats ...`: `/metrics` carries
`db_client_operation_duration_seconds_count{db_system="microsoft.sql_server",db_operation="create"}`,
stdout carries the span with `db.system=microsoft.sql_server`, and the output includes the
`_app_gorm_access` access log. `slow-threshold=200ms` additionally swaps in gorm's slow-query
logger (routed through go-spring.org/log, TagAppDef, plain-text body).

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup fails: "one of host or service-name must be set" | both empty | set one (binding validation). |
| Startup ping timeout against a healthy host | server still initializing (mssql image is slow) | rely on the compose healthcheck, not the open port. |
| TLS trust error on the startup probe (`ping=true`) or first query | `tls.enabled=true` without `insecure-skip-verify`/`ca-file` | add trust or disable encrypt (§4.1). |
| Expecting mTLS, client never presents a cert | `tls.cert-file`/`key-file` cannot be expressed in the DSN | use a custom connector for mTLS. |
| Cert hostname mismatch with a discovery endpoint | the endpoint host is not the name in the certificate (`tls.server-name` unset defaults the check to the endpoint host) | set `tls.server-name` to the certificate's name (→ `hostNameInCertificate`). |
| Discovery instance never connects | backend label mismatch (`discovery` key) or service not registered | check the bean name vs config; resolver errors log at startup. |
| Login timeouts under load | `connect-timeout` too low | raise, or leave 0 for the driver default. |
| `key`/`value` column SQL errors | reserved words in SQL Server | remap via gorm tags (`column:kkey`), as examples/basic/ does. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 9 value tags (8 connection keys + the `tls` block; 6 keys inside it, with cert-file/key-file rejected at bind; shared keys in gormcore USAGE) |
| Required | 2 (`user`, `db`, expr `$ != ''`) + host-or-service-name |
| Quickstart external deps | 1 (SQL Server, docker) |
| Dead bound keys | 0 (`tls.cert-file`/`key-file` are rejected at bind, not silently dead) |
| "Watch out" entries | 5 |

Design suspects: no path to a `*tls.Config`-based connector for mTLS. The
"dummy host/port still required for DSN parsing" suspect was closed 2026-12-17 — the discovery
arm fills host/port from the seed endpoint before parsing, so examples/discovery/ sets none.
