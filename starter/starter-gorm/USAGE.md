# starter-gorm (gormcore) Usage — Reference

Detailed usage reference for the shared scaffolding behind every go-spring gorm
dialect starter (mysql, postgresql, sqlite, sqlserver, clickhouse). It is not
imported by applications directly — import a `starter-gorm-<dialect>` and
everything documented here comes along. All behavior claims are verified against
this module's source (`gorm.go`, `open.go`, `module.go`,
`health.go`, `observe/plugin.go`, `resilience/callbacks.go`) and the runnable
examples under `starter-gorm-mysql/examples/`. **GORM semantics (models,
associations, transactions, migrator) are [gorm's documentation](https://gorm.io/docs/)**
— everything below is go-spring's increment: assembly, config binding, observe,
resilience, health, teardown.

This doc is **the single shared reference**; each dialect USAGE documents only
its own DSN/TLS/discovery keys and points here for everything else.

---

## 1. Complete worked project

A realistic service using gorm over MySQL with health probes, metrics, tracing
and runtime fault injection. File tree:

```
demo/
├── go.mod
├── main.go
├── dao.go
├── conf/
│   ├── app.properties
│   └── governance.yaml
```

**go.mod** (module deps that matter):

```
require (
    gorm.io/gorm                latest
    gorm.io/driver/mysql        latest
    go-spring.org/spring         v1.3.x
    go-spring.org/starter-gorm-mysql latest  // brings in starter-gorm (gormcore)
    go-spring.org/starter-actuator latest   // optional: probes + /metrics
    go-spring.org/starter-otel     latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "demo/dao"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-gorm-mysql" // registers spring.gorm entries with backend=mysql
    _ "go-spring.org/starter-otel"
)

func main() {
    gs.Provide(&dao.Repository{}).As[gs.Rooter]()
    gs.Run()
}
```

**dao.go** — the application's entire data access surface:

```go
package dao

import (
    "context"

    "go-spring.org/cloud/governance/dataplane/outbound"
    "go-spring.org/spring/gs"
    gormcore "go-spring.org/starter-gorm"
    StarterGormMySQL "go-spring.org/starter-gorm-mysql"
    "gorm.io/gorm"
)

// User is a demo model (gorm semantics: https://gorm.io/docs/models.html).
type User struct {
    ID    uint   `gorm:"primaryKey"`
    Email string `gorm:"size:128;uniqueIndex"`
    Name  string `gorm:"size:64"`
}

// Repository injects the "primary" instance by name. The bean type is the
// shared gormcore.DB (embeds *gorm.DB, so all gorm methods promote unchanged),
// the same type for every gorm dialect starter. A second instance ("replica")
// would be autowire:"replica"; each instance also contributes its own health
// indicator.
type Repository struct {
    DB *gormcore.DB `autowire:"primary"`
}

// Per-instance extension point: each dialect starter exposes a Driver bean
// interface; an entry's ${driver} key selects one by name. A custom Driver
// wraps the bundled DefaultDriver and customizes the returned *gormcore.DB.
type corpDriver struct{ StarterGormMySQL.DefaultDriver }

func (corpDriver) CreateClient(ctx context.Context, name string, c StarterGormMySQL.Config, runtime *outbound.Runtime) (*gormcore.DB, error) {
    db, err := (StarterGormMySQL.DefaultDriver{}).CreateClient(ctx, name, c, runtime)
    if err != nil {
        return nil, err
    }
    if err := db.Use(corpPlugin{}); err != nil {
        _ = db.Close()
        return nil, err
    }
    return db, nil
}

func init() {
    gs.Provide(func() StarterGormMySQL.Driver { return corpDriver{} }).Name("corp")
}

// PoolStats exposes runtime connection-pool numbers without OTel.
func (r *Repository) PoolStats() (open, inUse, idle int) {
    st := r.DB.Stats()
    return st.OpenConnections, st.InUse, st.Idle
}
```

**conf/app.properties** — the complete shared surface (dialect-specific
`user/password/addr/db/tls/...` keys are documented in the dialect USAGE):

```properties
# --- gorm instance "primary" (dialect keys abbreviated) ---------------------
spring.gorm.primary.backend=mysql
spring.gorm.primary.user=root
spring.gorm.primary.password=123456
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=test
spring.gorm.primary.driver=corp      # custom Driver bean (see dao.go)

# Selected shared keys (the full per-key table is §3):
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms

# --- actuator (aggregates the per-instance gorm health indicators) ----------
spring.actuator.addr=:9370

# --- observability (starter-otel) -------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0        # /metrics via actuator only

# --- governance (runtime fault injection / breaker / retry) ------------------
# NOTE: governance RULES go in conf/{timeoutretry,breaker,ratelimit}.properties, wired by examples/governance/source.go (see cloud/governance/capability/source's USAGE).
spring.governance.client.resilience.error-threshold=20
spring.governance.client.resilience.open-duration=5s
spring.governance.client.resilience.max-retries=1
spring.governance.client.resilience.timeout=500ms
# Endpoint selection rides the same label: spring.governance.client.loadbalance.services[N].balancer /
# request-failures / suspend-for for "gorm:mysql:orders-db" rebuild the
# entry's chain from scratch (see cloud/governance/README.md §3.1).
```

Every dialect that dials through discovery injects `*outbound.Runtime` at construction and
lets `Common.NewPickPool` call `runtime.DiscoveryResolver(...)` and then
`runtime.LoadBalance.Chain(resolver, service)` to register the governed chain under the entry's
service label — the same label that
already carries its protection policy — so `balancer` / `request-failures` / `suspend-for`
rebuild the chain (a fresh balancer, tracker and pool), without restarting or rebuilding the client.
Each round settles its picked peer with that round's outcome, so `request-failures`/`suspend-for`
evict endpoints that keep failing *statements* (including dial failures), and a retry re-picks
around them. Direct (`addr`/`host`-only) entries have no candidate set, so these keys are inert
for them.

External dependencies (docker):

```bash
docker run -d --name mysql -e MYSQL_ROOT_PASSWORD=123456 -e MYSQL_DATABASE=test -p 3306:3306 mysql:8
docker run -d --name jaeger -p 16686:16686 -p 4317:4317 jaegertracing/all-in-one:1.76.0
```

**Verify**:

```bash
go run .                                        # container starts; assembled (connects on first query unless ping=true)
curl -s :9370/readyz                            # UP, includes gorm:mysql:primary
curl -s :9370/metrics | grep db_client_operation_duration
# Jaeger UI: http://127.0.0.1:16686 — service "demo", span "query" per operation
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle timeline

```
import starter-gorm-mysql
  └─ init: gs.Module(gs.OnProperty("spring.gorm"))  [prefix check: any entry fires it]
        └─ registration lives in the starter (this file), construction is shared
gs.Run()
  ├─ config bind: conf.BindByBackend over ${spring.gorm} (backend=mysql) → one Config per <name>,
  │    followed by Config.Validate (cross-field rules such as address-or-service-name)
  ├─ per instance <name>:
  │    ├─ newClient (injects *outbound.Runtime; picks the Driver bean by ${driver}, DefaultDriver by default):
  │    │    Driver.CreateClient:
  │    │      build(ctx, c, runtime)  dialect builds DSN/dialector; resolves TLS,
  │    │                             service discovery, service label;
  │    │                             gormcore.Open: gorm.Open → applyPoolSQL (pool knobs)
  │    │                             → observe plugin → governance: builds executor
  │    │                             → ApplyCallbacks replaces six gorm processors
  │    ├─ if ping: startup probe: gormcore.StartupPing (HealthCheck → Ping, bounded
  │    │                  by ping-timeout) — after assembly
  │    ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)
  │    └─ unless health=false → Provide health.Indicator "gorm:mysql:<name>" (injects the *DB by name,
  │       exports as health.Indicator)  ← .Name is required: multi-instance beans
  │          share type (Indicator, *DB); without distinct names the container
  │          reports duplicate (Name,Type) keys
  ├─ bean wiring: gs assembles the *DB wrapper beans by name
  ├─ Run / readiness: actuator aggregates the indicators → /readyz UP
  └─ SIGTERM: DB.Close → exec.Close (plus txExec.Close for discovery entries) → dialect closers
     (TLS deregistration) → every endpoint *sql.DB pool closed
```

Assembly completes inside `gormcore.Open`, called by the dialect's `DefaultDriver.CreateClient` (observe + governance both applied, so
the DB is complete when the constructor returns — nothing patches it afterwards)
before the client is probed. Failure at any step (dialect build, gorm.Open, pool,
observe plugin, governance) fails that instance's creation and runs
the dialect's closers — a misconfigured address or bad credentials surface at
boot, not on first query.

### 2.2 The callback chain for ONE query — exact order and why

`db.Raw("SELECT ...")` (or First/Create/Update/Delete/Row) executes:

```
gorm:query processor chain
  gorm:query  ← REPLACED by the resilience callback:
        op := plugin.Operation(tx, "query")   // observe: dry-runs the dialect's own
                                              // gorm:query body on a session sharing
                                              // this statement, so the SQL is built
                                              // without being executed (name,
                                              // db.system/db.operation, db.statement,
                                              // access tag)
        chain.Run(ctx, exec, op, ...)         // op passed explicitly, not on ctx
          ├─ outbound observe (outermost): EMITS the call span,
          │    db.client.operation.duration, the attempt-level
          │    db.client.attempt.duration, db.client.active_requests, one access log
          └─ resilience (rate limit / bulkhead / breaker / timeout / retry) → per round:
               loadbalance pick → fault injector (may short-circuit the attempt)
               → the ORIGINAL gorm:query body: reuses the SQL already built, executes,
                 applies gorm's own logger (slow-query warn, see slow-threshold)
```

Rationale (from source comments, verified):

- **The plugin builds the operation; the outbound observe layer emits** (observe/plugin.go):
  the observe plugin builds a `chain.Operation` and nothing else. The resilience
  callback around `gorm:query` asks the plugin for it (`Plugin.Operation(tx, "query")`)
  and passes it explicitly to `chain.Run`. The signals are emitted by the
  `cloud/governance/dataplane/outbound/observe` layer at the outermost position of
  the `exec` chain — the one point that sees a whole call, retries included — so
  there is exactly one emitter across the client family and no duplicate span/metric/log.
- **The SQL is resolved by a dry-run, not a second build** (observe/plugin.go):
  gorm builds the statement inside the very `gorm:query` processor the resilience
  layer wraps, so it is unknown at the declaration point. The plugin captures the
  dialect's own processor in `Initialize` and dry-runs it on a session that shares
  the statement: the build runs, the dry-run stops before the driver, and the real
  run reuses the SQL left behind — one build, by gorm's own code, not a copy of it.
- **Addressing is per round, over one vendor pool PER endpoint** (endpoint.go):
  when the entry routes by `service-name`, the governance executor picks a peer
  for every round and the routing `gorm.ConnPool` executes the statement on that
  peer's own `*sql.DB`. A retry re-picks (excluding the peers this call already
  failed against) and therefore lands on another pool; a republished endpoint set
  opens pools for the new addresses and closes the departed ones. One pool per
  endpoint means `max-open-conns` is a per-endpoint budget. `PrepareStmt` is
  incompatible with this routing (a cached `*sql.Stmt` is bound to the endpoint
  it was prepared on), so leave it off for discovery-routed entries.
- **Resilience replaces the processor itself** (`ApplyCallbacks` in
  `resilience/callbacks.go`): the
  same backend-neutral Executor other starters drive through a redis Hook or
  grpc interceptor is here driven through gorm's callback chain — one shared
  implementation instead of five per-dialect copies.
- **`gorm.ErrRecordNotFound` is success** (`runGuard` in `resilience/callbacks.go`): "no rows"
  is a normal outcome, not a fault — it must not trip the breaker (the DB analog
  of redis.Nil).
- **Rejection propagation** (the callback wrapper in `resilience/callbacks.go`): a resilience rejection
  (rate-limited / circuit-open / bulkhead-full) or a fault-injected error is put
  on `tx.Error`; a real op error is left as gorm set it.
- **No-op with governance off**: the governance beans are always present (each is
  registered by the package that owns it, which this starter imports), so "off" is an unarmed manager
  (no matching rule / no rule source), whose resolved executor is a
  transparent pass-through — callbacks still wrap but add no behavior, so the
  chain costs nothing to leave installed. The resilience manager is required —
  a hand-built client (an example, a test) must supply one too, since the
  container always does; opening a DB without it is a wiring error, not a
  graceful degrade.

### 2.3 Transactions

`db.Transaction(...)` runs on a session `*gorm.DB`; the replaced processors are
inherited by sessions, so every statement inside the transaction is individually
observed and guarded (the transaction as a whole is not a separate span).

For a discovery-routed entry, `Begin` picks ONE peer and binds the transaction to
that endpoint's pool. Statements inside then run on that connection with an
executor that has NO addressing (they must not re-pick) and are marked
`NoRetry` — a failed statement inside a transaction usually leaves it unusable,
so replaying it is at best wasted and at worst wrong. The peer is settled once,
at `Commit`/`Rollback`, with that call's error. A transaction therefore does not
move traffic between endpoints; only statements outside it do.

---

## 3. Per-key behavior reference

All keys live at `spring.gorm.<name>.*` (embedded `Common`, bound at the same
level as the dialect's own fields); the entry's `backend` key selects the
dialect starter that claims it. `Common` has 12 keys (`PoolSettings` 8 plus
`service-name`/`discovery`/`scheme`/`retry-writes`); adding the `backend`
discriminator gives the 13 rows below. sqlite embeds only `PoolSettings` (8
keys) plus its own `retry-writes`, and binds none of the discovery trio.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required.** Names the dialect that owns the entry (`mysql`, `postgresql`, `sqlite`, `sqlserver`, `clickhouse`). Only that dialect's starter binds the entry; the others skip it. | Missing → wiring error naming the entry. Unknown value → no starter claims it, so the entry silently registers nothing. |
| `max-open-conns` | int | 0 | `>0` → `sql.DB.SetMaxOpenConns`; 0 = database/sql unlimited. | Too low under concurrency → `WaitCount` grows, queries queue (visible via `gormcore.Stats`). |
| `max-idle-conns` | int | 0 | `>0` → `SetMaxIdleConns`; 0 = database/sql default (2). | 0 with high QPS → constant reconnect churn; > max-open is clamped by database/sql. |
| `conn-max-lifetime` | duration | 0 | `>0` → `SetConnMaxLifetime`; 0 = unlimited. | 0 against a LB that silently drops idle conns → stale-connection errors mid-run. |
| `conn-max-idle-time` | duration | 0 | `>0` → `SetConnMaxIdleTime`; 0 = unlimited. | Mostly interacts with lifetime above. |
| `ping-timeout` | duration | 1500ms | Bounds the startup connectivity probe (`PingContext`) — which runs only when `ping=true`. gorm's automatic ping is disabled, so this is the only construction-time connection check. `<=0` falls back to 1500ms. | Too small → boot failure on a cold/slow DB; huge → slow boot when the DB is down. |
| `slow-threshold` | duration | 0 | Installs a warn-level gorm logger whose output is routed through **go-spring.org/log** (`log.Warn`, TagAppDef) — it lands in the configured appenders, not raw stdout. `>0` logs queries slower than the threshold; `0` disables slow-query logging while SQL errors are still reported. ⚠ The message body is GORM's one-line text, not structured fields. | `0` → no slow log; expecting structured fields → the payload is plain text (use the access log for that). |
| `service-name` | string | — | Switches addressing to service discovery: the client is opened over the first live endpoint, then every governed round picks a peer and executes on that endpoint's own pool (a retry re-picks; a republished endpoint set follows and departed pools are reclaimed). When set, `addr` (`host` for postgresql/sqlserver) is ignored — the discovery examples leave it unset, and setting it logs a warning. In mesh mode (`GS_MESH_MODE=on`) a sidecar owns discovery and `addr`/`host` is used as-is. ⚠ `max-open-conns` becomes a per-endpoint budget; `PrepareStmt` is unsupported in this mode. | Unset + no `addr`/`host` → dialect binding validation error ("one of addr or service-name must be set", or the host variant). |
| `scheme` | string | — | Narrows discovery to endpoints of one transport scheme (e.g. `tls`). ⚠ Dead unless `service-name` is set (only consulted then). | Set without service-name → silently ignored. |
| `discovery` | string | — | Which registered discovery backend resolves `service-name`. There is no family-wide fallback: the entry names its backend. ⚠ Dead unless `service-name` is set. | Unset or an unregistered name while service-name is set → boot error; set without service-name → silently ignored. |
| `ping` | bool | false | Opt-in startup probe: after assembly `gormcore.HealthCheck` pings once within `ping-timeout` and fails startup on an unreachable DB. Off by default: construction does not connect — gorm's automatic ping is disabled and the mysql/clickhouse `SELECT VERSION()` probes are skipped — so a backend that is not up yet surfaces on first use. ⚠ With mysql/clickhouse the migrator flags derived from the server version (MariaDB / old MySQL, ClickHouse < 20.4 / 21.11) are not set; supply a custom `Driver` bean if you need them. SQLite still opens its local file and reads `sqlite_version()` at construction. | Expecting fail-fast without setting it → boot "succeeds", first query fails. |
| `health` | bool | true | Contributes the `gorm:<dialect>:<entry>` health.Indicator for the instance; false keeps it out of aggregate health. | false → no indicator bean; readiness of that DB is no longer reported. |
| `retry-writes` | bool | false | Lifts the no-retry guard on write statements (create/update/delete/raw): only when true does a governance `retry.*` re-run a write; reads are unaffected. | Off: writes are not retried. On: duplicates are the configurer's responsibility. |

Dead-key notes: for **sqlite** the whole discovery trio (`service-name`/`scheme`/
`discovery`) is structurally inapplicable — its Config embeds only `PoolSettings`,
so these keys are not bound and are silently ignored if set.

---

## 4. Verification & fault drills

### 4.1 Observe signals (per operation)

The gorm plugin only builds each operation's identity; the signals are emitted
by the outbound observe layer at the outermost position of the executor chain
(see §2.2). With starter-otel imported (see §1 config):

- **Span**: one per operation, named by kind (`query`/`create`/`update`/`delete`),
  attributes `db.system=mysql`, `db.operation`, the SQL statement, and `status`;
  check Jaeger (`http://127.0.0.1:16686`, service = your
  `spring.observability.service-name`).
- **Metrics**: histograms `db.client.operation.duration` (the whole call, retries
  and backoff included) and `db.client.attempt.duration` (one downstream try),
  each labelled `db.system`, `db.operation`, `status`, plus the in-flight gauge
  `db.client.active_requests`:

```bash
curl -s :9370/metrics | grep -E 'db_client_(operation|attempt)_duration'
```

- **Access log**: tag `_app_gorm_access`, one structured record per operation —
  system, operation, status, duration, error, and the SQL statement (truncated
  at 512 bytes) once gorm has built it. Severity: error → Warn, plain success →
  Info, success with SQL → Debug.

```bash
go run . 2>&1 | grep _app_gorm_access
```

### 4.2 Slow-log drill

1. Configure `slow-threshold=200ms` (as in §1).
2. Trigger a slow query (must run as its own statement):

```bash
# via your app's SQL surface, or add a debug handler executing:
#   db.Raw("SELECT SLEEP(1)").Scan(&x)
```

3. Expect a gorm slow-query warn line via **go-spring.org/log** (TagAppDef, plain-text
   message body) after ~1s. The same query also shows in the access log /
   duration histogram regardless of slow-threshold.

### 4.3 Health flip drill (stop the DB → readiness goes down)

```bash
go run . &                              # or your long-running mode
curl -s :9370/readyz                    # 200 UP — includes gorm:mysql:primary
docker stop mysql                       # kill the database
curl -s :9370/readyz                    # 503 DOWN — the per-instance indicator
                                        # (pool PingContext) fails
docker start mysql && sleep 3
curl -s :9370/readyz                    # recovers to 200 once the DB is back
```

The indicator name is `gorm:<dialect>:<name>` (e.g. `gorm:mysql:primary`);
`/health` on the actuator lists the component detail. Rejections here do NOT
trip the resilience breaker — the health check does not go through the callback
chain: a direct instance delegates to `Ping` (`sqlDB.PingContext` directly), and
a discovery-routed one goes through `HealthCheck`'s `router.Ping`, probing one
live endpoint under the current selection.

### 4.4 Fault / resilience drill (no restart)

A runnable example is [starter-gorm-mysql/examples/governance](../starter-gorm-mysql/examples/governance/):
it uses three `source.FileSource` beans to read
`conf/{timeoutretry,breaker,ratelimit}.properties` (see cloud/governance/capability/source's
USAGE; `examples/governance/source.go` is the ready-made wiring), so rewriting a rule file
takes effect while the app runs:

1. `./check.sh` (starts MySQL and runs the smoke) or `docker compose up -d && go run .`.
2. timeout/retry: tighten timeout to 20ms — the slow query fails with `ErrCallTimeout`
   (or `context.DeadlineExceeded`); restoring 2s lets calls through again.
3. breaker: a threshold-1 rule trips on the timeout failure; subsequent calls fail fast
   with `ErrCircuitOpen` before SQL; pushing a new breaker document resets the breaker table.
4. rate limit: a rate-limit=2 rule pushed while running turns part of a burst away with
   `ErrRateLimited`.
5. Fault injection uses `spring.fault.client.rules[]` (e.g. `service`, `rate`, `error`,
   plus `spring.fault.run-id`; see cloud/governance's USAGE): injected attempts
   short-circuit before SQL, the error lands on `tx.Error`, and it is visible in the
   access log and the `db.client.operation.duration` error-status buckets.

### 4.5 Connection-pool verification

`gormcore.Stats(db)` returns `(sql.DBStats, error)` while `(*gormcore.DB).Stats()`
returns `sql.DBStats` directly (the sum over per-endpoint pools for a discovery
entry) — both without OTel. Expose it on a debug endpoint and watch
`OpenConnections`/`InUse`/`WaitCount` under load (the `examples/load/` harness
drives exactly this loop).

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails with `startup ping failed` (wrapped as `failed to create gorm client`) | DB unreachable/credentials wrong within `ping-timeout` | Emitted only when `ping=true`; fix addr/credentials, raise `ping-timeout` for cold starts. Deliberate fail-fast, not a bug. |
| No beans register at all | No `spring.gorm` entries — `OnProperty(prefix)` never fires | Add at least one instance block; nothing activates by default. |
| No bean for an entry that exists | The entry's `backend` names a dialect whose starter is not imported | Import the matching `starter-gorm-<dialect>` (or fix the `backend` value). |
| Container fails: duplicate beans | A second Provide of `*DB`/`health.Indicator` without `.Name` | Don't re-provide DB beans yourself; the DB beans are named after their entry (e.g. `primary`) and the health indicators `gorm:<dialect>:<entry>` (registered by each dialect starter's `gs.Module`). |
| Injection error "not a simple value"/type mismatch | Injecting `*gorm.DB` instead of the wrapper | Autowire the shared `*gormcore.DB` bean; it embeds `*gorm.DB`. |
| No db.* spans/metrics/access log | starter-otel not imported | Import starter-otel; the observe plugin is always installed, so with providers present every operation declares its identity. |
| Slow-query lines are plain text | `slow-threshold` routes GORM's warn output through go-spring.org/log, but the message body is GORM's one-line text | Filter by message; for structured slow logs use the access log instead. |
| Queries rejected with rate-limited/circuit-open errors | Governance resilience engaged (or fault fired) | Intended protection; check `spring.governance.*` config and the fault drill steps (§4.4). |
| Stale connection errors after hours | LB/firewall dropping idle TCP; `conn-max-lifetime=0` | Set `conn-max-lifetime` below the infrastructure's idle cut. |
| `breakers trip on legitimate "not found"` — they don't | `gorm.ErrRecordNotFound` treated as success | By design (`runGuard` in `resilience/callbacks.go`); only real errors feed the breaker. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Shared config keys | 12 (`Common`; `backend` is the partition discriminator, see the table) |
| Required | 0 here (dialects own their required keys, e.g. mysql `user`/`db`) |
| Quickstart external deps | 1 (a database; +1 collector for full observability) |
| "Watch out" entries | 4 |

Design suspects (for the audit ledger): slow-threshold logger carries GORM's
plain-text message body (routed via go-spring.org/log since 2026-08, no longer
stdlib stdout); `Common` no longer carries the discovery trio for sqlite —
the sqlite starter embeds only `PoolSettings`; per-operation span but no
transaction-level span (correlation of a transaction's statements is by context
only); the observe plugin resolves the SQL by dry-running the dialect's own
processor before the call (observe/plugin.go) — it duplicates no gorm build code
and builds the statement once, but it does invoke that processor twice (the
dry build and the real run), so a future gorm that gives the statement earlier
would let that indirection go.
