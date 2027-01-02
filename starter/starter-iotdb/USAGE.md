# starter-iotdb Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). The IoTDB data
models, SQL and the native Go client APIs are Apache IoTDB's own documentation;
this file documents the Go-Spring increment. The behavior below is implemented
by the module's `starter.go`, `config.go`, `driver.go`, `client.go`,
`session.go`, `table.go`, `tree.go`, `health.go` and `run.go`, and is exercised
by the runnable [examples/basic/](examples/basic/),
[examples/governance/](examples/governance/),
[examples/observability/](examples/observability/),
[examples/load/](examples/load/), [examples/driver/](examples/driver/) and
[examples/discovery/](examples/discovery/).

**Activation**: any `spring.iotdb` key (the module is
`OnProperty("spring.iotdb")`, a prefix check). The prefix names the
implementation, so every `spring.iotdb.<name>` entry is bound directly by
`conf.BindEach` — there is no `backend` discriminator. Each entry creates one
`*StarterIoTDB.Client` bean named `<name>`, plus a health indicator named
`iotdb:<name>` when `health` is true.

---

## 1. Complete worked project

The example uses three instances on one IoTDB 2.0.10 server: an `admin`
table-model instance without a database (to create the table database), a
`table` instance pointing at that database, and a `tree` instance. The admin
entry sets `spring.iotdb.admin.pool.max-active=1` and uses its empty-database pool
to verify that commented `USE` input is rejected without changing the reused
session. File tree:

```
demo/
├── go.mod
├── main.go
├── service.go
├── conf/
│   └── app.properties
└── (optional) docker-compose.yml
```

**go.mod** (the dependencies that matter):

```
require (
    github.com/apache/iotdb-client-go/v2 v2.0.10
    go-spring.org/spring                v1.3.x
    go-spring.org/starter-iotdb         latest
    go-spring.org/starter-actuator      latest   // optional: readiness + /metrics
    go-spring.org/starter-otel          latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-iotdb"
)

func main() { gs.Run() }
```

**service.go** — inject the three named clients:

```go
package service

import (
    "context"

    "github.com/apache/iotdb-client-go/v2/client"
    "go-spring.org/starter-iotdb"
)

type Service struct {
    Admin *StarterIoTDB.Client `autowire:"admin"`
    Table *StarterIoTDB.Client `autowire:"table"`
    Tree  *StarterIoTDB.Client `autowire:"tree"`
}

func (s *Service) Run(ctx context.Context) error {
    if err := s.Admin.Exec(ctx, "CREATE DATABASE IF NOT EXISTS iotdb_smoke_table"); err != nil {
        return err
    }
    if err := s.Table.Exec(ctx,
        "CREATE TABLE IF NOT EXISTS readings (device STRING TAG, temperature DOUBLE FIELD)"); err != nil {
        return err
    }
    if err := s.Tree.Exec(ctx, "CREATE DATABASE root.iotdb_smoke"); err != nil {
        return err
    }
    if err := s.Tree.Exec(ctx,
        "CREATE TIMESERIES root.iotdb_smoke.d1.temperature WITH DATATYPE=DOUBLE, ENCODING=PLAIN"); err != nil {
        return err
    }

    tablet, err := client.NewRelationalTablet("readings", []*client.MeasurementSchema{
        {Measurement: "device", DataType: client.STRING},
        {Measurement: "temperature", DataType: client.DOUBLE},
    }, []client.ColumnCategory{client.TAG, client.FIELD}, 1)
    if err != nil {
        return err
    }
    tablet.SetTimestamp(1_700_000_000_000, 0)
    tablet.SetValueAt("d1", 0, 0)
    tablet.SetValueAt(21.5, 1, 0)
    tablet.RowSize = 1
    if err := s.Table.Insert(ctx, tablet); err != nil {
        return err
    }
    return StarterIoTDB.HealthCheck(ctx, s.Table)
}
```

**conf/app.properties** — the complete surface used above:

```properties
# admin is a table-model client without a database: it creates the table database.
# Its one-session pool exercises the commented-USE rejection regression.
spring.iotdb.admin.model=table
spring.iotdb.admin.host=127.0.0.1
spring.iotdb.admin.port=6667
spring.iotdb.admin.username=root
spring.iotdb.admin.password=root
spring.iotdb.admin.ping=true
spring.iotdb.admin.pool.max-active=1

spring.iotdb.table.model=table
spring.iotdb.table.host=127.0.0.1
spring.iotdb.table.port=6667
spring.iotdb.table.username=root
spring.iotdb.table.password=root
spring.iotdb.table.database=iotdb_smoke_table

spring.iotdb.tree.model=tree
spring.iotdb.tree.host=127.0.0.1
spring.iotdb.tree.port=6667
spring.iotdb.tree.username=root
spring.iotdb.tree.password=root
```

**Verify** against the bundled example (IoTDB 2.0.10 in Docker):

```bash
cd starter/starter-iotdb/examples/basic
docker compose -p gs-iotdb-example up -d
go run .
# prints: IoTDB round trip OK: table=21.5 tree=22.5
docker compose -p gs-iotdb-example down -v
```

The example's `check.sh` runs the same flow with the repository's smoke helpers
and tears the container down afterwards. The compose service sets
`dn_rpc_address=0.0.0.0`, caps `MEMORY_SIZE`, and gates on the DataNode's own
"set up successfully" log line because the RPC port opens before the server is
ready. [examples/governance/](examples/governance/) drives the same client
through hot-reloaded timeout, breaker and rate-limit rules against a local TCP
proxy fronting IoTDB.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-iotdb
  └─ starter.Component("iotdb", Kind("iotdb"), Claims("${spring.iotdb}", ""), Config[Config]())
  └─ gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")
  └─ gs.Module(OnProperty("spring.iotdb"))
        └─ hide `spring.iotdb.default-driver` from the binder
        └─ conf.BindEach(p, "${spring.iotdb}", ...)
              ├─ Provide(newClient, name, Config, Driver, *outbound.Runtime).Name(<name>)
              │       .Destroy((*Client).Close)
              └─ Provide health.Indicator named "iotdb:<name>" (unless health=false)

gs.Run()
  ├─ newClient: the selected Driver builds the client
  │     └─ DefaultDriver: in discovery mode resolves the service-name endpoint
  │           snapshot once as node-urls seeds (mesh ignores service-name) →
  │           poolConfig (address, credentials, TLS, fetch size,
  │           time zone, retry count, database) →
  │           TableSessionPool (model=table) or SessionPool (model=tree) →
  │           NewTableClient / NewTreeClient:
  │           ExecutorFor("iotdb", "iotdb:<address>", nil, TimeoutRetry)
  │           wrapped by GuardCall over RawCall
  ├─ ping=true only: HealthCheck runs once (wall-clock ping-timeout); failure destroys the client
  └─ SIGTERM / shutdown: Client.Close releases the chain and closes the pool
        (idempotent: repeated calls return the first result)
```

Validation runs in two layers at bind time: the field `expr` tags enforce
single-field rules (`model` is `table` or `tree`; `fetch-size` is positive and
at most the int32 limit; `connect-retry-max`, `ping-timeout`,
`pool.connection-timeout` and `pool.wait-timeout` are positive; `port` is in
0..65535), and `Config.Validate`, the `conf.Validator` hook, checks cross-field
rules (at least one address form, `host` and `node-urls` mutually exclusive,
`host` without a port and `port` 1..65535 when `host` is set, `node-urls` entry
format and port range, paired credentials, and positive `pool.max-active`). A
hand-built `Config` handed to `DefaultDriver` or a custom `Driver` is not
validated again: the caller must call `Config.Validate()` itself and uphold the
single-field `expr` rules as well (an unknown `model` handed to `DefaultDriver`
does not error but falls through to the table model). Pool creation does not
open a connection; the first session acquisition opens one.

`newClient` has no `Init` phase: the Driver returns a complete `*Client`
(identity, executor and chain) and `Client.Close` is the single teardown
point; it is idempotent — the first call releases the chain and closes the
pool, and repeated calls (including concurrent ones) return the first result
without touching the pool again. A failed startup probe destroys the client
instead of leaving its pool behind.

### 2.2 Session and call lifecycle

Each `Insert`, `Exec` and `Query` acquires a session from the model's native
pool and returns it when the attempt finishes:

- **table model**: `TableSessionPool.GetSession` returns
  `client.ITableSession`; releasing it calls its `Close`, which returns the
  session to the pool. A query's result set keeps the session checked out until
  the result set is closed.
- **tree model**: `SessionPool.GetSession` returns a `client.Session`;
  releasing it calls `SessionPool.PutBack`. Calling `Session.Close` here would
  close the connection, so the starter never does that on the normal path.

A call runs through `GuardCall` (which declares the service on the operation) →
the resilience executor → `RawCall` → the session. The executor sees the whole
call, including retries. Retries re-acquire a session per attempt. A server
verdict (`*client.ExecutionError` or `*client.BatchError`) is marked as an
answer before the round settles, so it is not breaker or suspension evidence;
the caller still receives the server error. Transport failures follow the
executor's retry policy.

`Query` runs the execute call under the executor and then invokes the callback
with a `*Rows` while the session is still borrowed. Each `Rows.Next(ctx)` is
its own governed `fetch` call (never retried, with the same timeout, breaker,
limiter and observability as the opening query); the typed getters promoted
from the embedded `*client.SessionDataSet` send no RPC, and `Rows.Close` is
ungoverned so cleanup is never blocked by an open breaker. The embedded
`SessionDataSet` field is the raw escape hatch — calling its `Next` or `Close`
bypasses governance. The starter closes the result set and releases the
session after the callback returns, including on a panic. Do not retain `Rows`
or hand it to another goroutine after the callback.

The library's `SessionDataSet.Next` carries the `timeoutMs` captured when the
query was executed and ignores the per-fetch context. A `Rows.Next` governance
timeout can therefore classify an expired call in the access log, but cannot
cancel a fetch already in flight.

Health checks are the exception: `HealthCheck` takes a session directly from
the pool and does not enter the governance chain. A readiness probe must reflect
the backend rather than a limiter or an open circuit, and must not feed
operation metrics or breaker statistics. The probe's `ping-timeout` is enforced
by the starter on its own wall clock (§3.3); the native call underneath ignores
context.

Context handling has three limits that come from the client library:

1. `Insert` and `Exec` take no context. The starter checks the context before
   starting and then calls the library; an in-flight native call is not
   cancelled.
2. `Query` converts the context deadline to the millisecond timeout the
   library's query method accepts, and that value only bounds server-side work
   in the request; the client read has no deadline. The tree `Ping` receives
   the context itself, but upstream thrift does not consume the context
   deadline and the client sets no socket timeout (SocketTimeout is 0), so the
   deadline has no effect; the table `SHOW DATABASES` also has only the
   server-side timeout.
3. Waiting for a free session is bounded by `pool.wait-timeout`; a standalone
   session's `pool.connection-timeout` covers only dial and TLS handshake and
   does not cover the `OpenSession` that follows — if `OpenSession` hangs,
   acquiring a session blocks indefinitely (`pool.wait-timeout` only limits
   waiting for a free session). The cluster `node-urls` (and discovery-seeded)
   path uses the client library's own connect behaviour and has a connection
   timeout of 0, so neither dial nor session opening has a client-side timeout.
   The shared governance `connect-timeout` is a dial-site budget for clients
   whose dial reads the round context; this starter's native dial does not
   consume it.

### 2.3 Model selection and API surface

`model` is fixed when the pool is constructed. An instance's `model` decides
the SQL dialect, the session type and the tablet flavour; a different model
needs a different entry.

The common client API is:

| Method | Table model | Tree model |
|---|---|---|
| `Insert(ctx, tablet)` | `ITableSession.Insert` with a tablet built by `client.NewRelationalTablet` | `Session.InsertTablet(tablet, false)` with a tablet built by `client.NewTablet`; the library sorts the tablet |
| `Exec(ctx, sql)` | table SQL, e.g. `CREATE TABLE`, `SELECT` through `Query` | tree SQL, e.g. `CREATE TIMESERIES` |
| `Query(ctx, sql, fn)` | `*Rows` is handed to `fn`; `Rows.Next(ctx)` is governed, the embedded `*client.SessionDataSet` promotes typed getters; the starter closes it | same |
| `HealthCheck(ctx, client)` | a read-only `SHOW DATABASES` query (starter wall-clock `ping-timeout`) | the session's `Ping` (starter wall-clock `ping-timeout`; the context has no effect in upstream thrift) |
| `Close()` | releases the executor and closes the table pool; idempotent, repeated calls return the first result | releases the executor and closes the tree pool; idempotent, repeated calls return the first result |

Tree-specific shortcuts such as `InsertRecord`, `InsertRecords`,
`InsertAlignedTablet`, `DeleteData` and time-zone setters are not part of the
common API. SQL through `Exec` and `Query` remains available. A tree-model
query result includes the client's `Time` column and the server's measurement
names, which are full paths; read a value with the name returned by
`rows.GetColumnNames()` (or a positional getter), not with a bare measurement
name.
The example's `resultColumn` helper accepts either the exact name or a
measurement suffix.

`Exec` and `Query` refuse a session-scoped `USE` at any statement boundary,
including after SQL comments (a leading `/* ... */` or `--` line comment) or a
semicolon; words inside comments, string literals and quoted identifiers are
not statements. The Client lends a session for one operation and immediately
returns it, so a session-scoped `USE` would either be lost before the next call
or leak into another borrower. Set `database` on the instance instead. The
table pool restores a configured database when its session is returned; the
tree pool does not have that reset, which is why tree entries normally leave
`database` empty and use full paths.

A custom `Driver` can build its own pool and call `NewTableClient` or
`NewTreeClient`; the Driver bean is selected by the entry's `driver` key, which
defaults to the family-level `spring.iotdb.default-driver`. The bundled
`DefaultDriver` is always registered, so once an application contributes another
`Driver` bean an empty selection is an ambiguity error — set `driver` on the
entry (or `default-driver` once) to name the bean. A hand-built `Config` handed
to `DefaultDriver` or a custom `Driver` is not validated again; call
`Config.Validate()` yourself when needed. `Client.SetCallWrapper`
installs a custom layer over the call chain (build-time only).

### 2.4 Service label and discovery

The governance service label is `iotdb:<service-name>` when `service-name` is
set, otherwise `iotdb:<address>`, where `<address>` is the first `node-urls`
entry or `host:port`. Limiter and breaker state is scoped per instance label:
two entries pointing at the same address share one bucket, while a multi-node
entry is one client labelled by its first node or service name.

With `service-name` set (and mesh mode off), the driver resolves the endpoint
snapshot once at construction and seeds the native pool's `node-urls` in
Endpoint eligibility order: non-disabled, healthy endpoints with `Weight != 0`
first, then the other healthy endpoints; when no endpoint reports healthy, it
falls back to non-disabled endpoints with `Weight != 0` first and then the
remaining non-disabled ones (a backend that does not track health leaves
`Healthy` false and naturally takes the fallback order). A configured
`host`/`node-urls` is ignored with a warning.
The library owns endpoint selection from there, so republishing addresses does
not re-seed a running pool. In mesh mode the service name is ignored and the
fixed address is dialed. Without `service-name`, `node-urls` is handed straight
to the client library. Discovery seeds take the cluster path, whose connection
timeout is 0 (see §2.2).

---

## 3. Configuration reference

All keys live under `spring.iotdb.<name>.`. Every entry is an instance; there is
no family-wide default bucket. `model` and the address determine what the entry
is; validation runs at bind time.

### 3.1 Instance, probe and baseline keys

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|---|---|---|---|---|
| `driver` | string | `""` | Names the `Driver` bean that assembles the client. Empty falls back to `spring.iotdb.default-driver`; when that is empty too, the single `Driver` bean in the container. | An application Driver plus an empty key → ambiguous bean error; a nonexistent name → boot error. |
| `spring.iotdb.default-driver` | string | `""` | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry. | Typo → the first entry that inherits it fails at boot. |
| `model` | string | `table` | `table` or `tree`; selects the native pool, SQL dialect, session type and tablet flavour. | Any other value → bind validation error. |
| `host` | string | `""` | RPC host for a standalone server. Set `host` and `port`, or `node-urls`, never both. A host must not include a port. Ignored with a warning when `service-name` resolves endpoints. | Missing all address forms, both fixed forms, or `host:port` in `host` → bind error. |
| `port` | int | `6667` | RPC port for a standalone server, 1..65535 when `host` is set. Ignored when `node-urls` is set. | Non-numeric/out of range → bind error; `0` is allowed only while ignored. |
| `node-urls` | array | `—` | Cluster/double-live RPC endpoints (`host:port`; bracketed IPv6 is accepted). Each port must be numeric and in 1..65535. Ignored with a warning when `service-name` resolves endpoints. | Malformed entry, missing host/port, non-numeric/out-of-range port, or combined with `host` → bind error. |
| `service-name` | string | `""` | Routes the entry through service discovery: the driver resolves the endpoint snapshot once at construction, orders it by Endpoint eligibility (non-disabled, healthy and `Weight != 0` first, then the other healthy endpoints; with no healthy endpoint, non-drained endpoints first and then the remaining non-disabled ones), and seeds the native pool with it. Empty means direct addressing. Mesh mode ignores it and dials the fixed address. | Set with no `discovery` backend or unresolvable/no endpoints → boot error. |
| `discovery` | string | `""` | Name of the discovery backend bean that resolves `service-name`. No family-wide fallback. | Names no bean → boot error. |
| `scheme` | string | `""` | Narrows discovery to endpoints of one transport scheme (e.g. `tls`). Empty returns every scheme; only consulted when `service-name` is set. | No matching endpoints → boot error. |
| `username` / `password` | string | `""` | Set both to authenticate; leave both empty for anonymous access. | Only one of the pair → bind error. |
| `database` | string | `""` | Initial database. For the table model it selects the table database; the tree model normally leaves it empty. | A table database that does not exist → session acquisition fails. |
| `fetch-size` | int | `1024` | Rows fetched per round trip. | Non-positive or larger than int32 → bind error. |
| `time-zone` | string | `Asia/Shanghai` | Session time zone; set `UTC` when the application must not depend on the host zone. | A name the server rejects surfaces at session acquisition. |
| `connect-retry-max` | int | `3` | Reconnect attempts inside the client library. | Non-positive → bind error. |
| `ping` | bool | `false` | Runs one `HealthCheck` at construction and fails startup when the probe returns an error. Off by default so a server that is not up yet does not block startup. The starter bounds the probe on its own wall clock by `ping-timeout` and returns a timeout when it expires (see `ping-timeout`). | `ping=true` against a down server → boot error; a non-responding server → startup fails with a timeout after `ping-timeout`. A table entry with `database` set also needs that database to exist at probe time. |
| `ping-timeout` | duration | `1500ms` | Wall-clock bound of the starter's own probe (`HealthCheck`, shared by the startup ping and the health indicator): session acquisition and the native ping/query run in the background and the probe returns a timeout error when the bound expires, regardless of whether the driver honours context. The native call underneath keeps running and holds the borrowed session until the driver returns (tree Ping has no socket timeout and may block until the connection breaks). | Non-positive → bind error; returns `iotdb: health check timed out after <value>` when it expires. |
| `health` | bool | `true` | Contributes a `health.Indicator` named `iotdb:<name>` for the actuator. | `health=false` → no `iotdb:<name>` component in `/readyz`. |
| `retry-writes` | bool | `false` | Lifts the no-retry guard on `Insert` and `Exec`; off by default because a governance retry re-runs the call as a new request. | `Insert`/`Exec` still run under timeout/breaker/limiter, just never retried. |
| `timeout` | duration | `0` | Wall-time budget of a governed call, retries and backoff included. Queries map it to the library's millisecond timeout in the request (server-side only); insert, non-query and tree Ping are native calls that cannot be cancelled in flight, so the governance timeout can only classify the timeout, not interrupt the call. | 0 adopts the conservative 3s floor; too small → slow calls end with the round deadline. |
| `connect-timeout` | duration | `0` | Dial-site budget for clients whose connect path reads the round context. The native IoTDB pool does not consume it; its connection budget is `pool.connection-timeout`. | 0 adopts the conservative 1s floor; does not change the native pool's own connect budget. |

### 3.2 Pool and TLS keys

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|---|---|---|---|---|
| `pool.max-active` | int | `10` | Maximum sessions in the native pool (`connpool.Settings.MaxActive`). | Non-positive → bind error. |
| `pool.max-idle` | int | `5` | Shared pool block key, accepted for a shared baseline; the native session pool has no idle stack and ignores it. | — |
| `pool.max-lifetime` | duration | `2m` | Shared pool block key, accepted for a shared baseline; the native session pool has no lifetime knob and ignores it. | — |
| `pool.connection-timeout` | duration | `5s` | Transport connect budget (dial + TLS handshake) for a standalone session; it does not cover the `OpenSession` that follows (if `OpenSession` hangs, acquiring a session blocks indefinitely). The cluster `node-urls` (and discovery-seeded) path does not receive this budget; its connection timeout is 0. | Non-positive → bind error; too small → acquisition fails on slow networks. |
| `pool.wait-timeout` | duration | `5s` | How long an operation waits for a free session when the pool is exhausted; it does not bound the `OpenSession` of a new session. | Non-positive → bind error; too small → "get session timeout" under load. |
| `pool.compression` | bool | `false` | RPC compression for this pool's sessions. | — |
| `tls.enabled` | bool | `false` | Enables client TLS through the shared `security.TLSConfig` block. | TLS files that cannot be loaded → boot error. |
| `tls.cert-file` / `tls.key-file` | string | empty | Client certificate/key for mutual TLS; set both. | One side only → TLS build error at boot. |
| `tls.ca-file` | string | empty | PEM bundle used to verify the server. | Missing or unreadable file → boot error. |
| `tls.server-name` | string | empty | Name checked against the server certificate. | Verification fails when the certificate does not match. |
| `tls.insecure-skip-verify` | bool | `false` | Disables peer verification; local testing only. | In production this removes server authentication. |

### 3.3 Health implementation

`HealthCheck` borrows a session directly from the native pool and bypasses the
governance chain. The starter enforces `ping-timeout` (or the 1500ms default
when unset) on its own wall clock: session acquisition and the native ping/query
run in a background goroutine, and the probe returns a timeout error
(`iotdb: health check timed out after <value>`) when the bound expires,
regardless of whether the driver honours context.

- **table**: runs `SHOW DATABASES` through the borrowed session; the context
  deadline is only converted into the millisecond timeout placed in the request
  for the server to enforce, and the client read has no deadline.
- **tree**: calls the session's `Ping(ctx)`; the upstream thrift call does not
  check the context deadline and the client sets no socket timeout, so the
  context itself is not a cutoff — the starter's wall clock is.

After the timeout returns, the native call keeps running and holds the borrowed
session until the driver returns (tree Ping may block until the connection
breaks). Session acquisition itself is likewise not controlled by context on the
driver side: waiting for a free session is bounded by `pool.wait-timeout`, and
standalone dial + TLS handshake by `pool.connection-timeout`, but `OpenSession`
is not bounded by that budget; the cluster `node-urls` (and discovery-seeded)
path has a connection timeout of 0. These native calls no longer block the probe
from returning, but the background probe keeps them until the driver returns.

### 3.4 Retry keys

The embedded `resilience.TimeoutRetry` is this instance's static baseline for
the governance executor; a rule pushed through the governance source wins. The
`timeout` and `connect-timeout` legs are documented in §3.1; the retry half is
below. A zero timeout or connect-timeout adopts the family's conservative floor
(3s / 1s); a zero retry schedule means no retry.

| Key | Type | Default | Behavior / interactions |
|---|---|---|---|
| `retry.max-retries` | int | `0` | Extra attempts after the first failure. |
| `retry.initial-interval` | duration | `0` | Backoff before the first retry. |
| `retry.multiplier` | float | `0` | Exponential growth factor of the retry interval. |
| `retry.max-interval` | duration | `0` | Upper cap on the grown interval. |
| `retry.randomization-factor` | float | `0` | Jitter fraction in [0,1). |
| `retry.retry-budget` | int | `0` | Cap on retries in flight for the executor. |

Retries apply only to transport exceptions (`thrift.TTransportException`); a
server verdict (`*client.ExecutionError` or `*client.BatchError`) is an answer
and is not retried. Retries re-acquire a session on each attempt. `Insert` and
`Exec` are writes and are marked no-retry unless `retry-writes=true`; `Rows.Next`
is never retried because a failed fetch leaves the result set in an uncertain
state.

### 3.5 Instrumentation

There are no observability config keys: instrumentation is always attached when
the client is built. Import `starter-otel` for real spans and metrics; without
it those signals are no-ops and only the access log is written. The declaration
is `db.system=iotdb` plus the operation word (`insert`, `exec`, `query`,
`fetch`); SQL is span/log detail and is not
a metric label.

The starter registers no `connpool` metrics: the two native session pools do
not expose statistics.

---

## 4. Verification & fault drills

### 4.1 Real-backend smoke

```bash
cd starter/starter-iotdb/examples/basic
./check.sh
```

The script starts `apache/iotdb:2.0.10-standalone`, waits for the DataNode's own
readiness line, runs the example and greps for `IoTDB round trip OK:`. It skips
with a warning when Docker is unavailable and tears the container down on exit.
Run `docker compose -p gs-iotdb-example down -v` before a manual rerun; the
example's tree setup uses `CREATE DATABASE` because the 2.0.10 tree parser does
not accept `IF NOT EXISTS` there. The governance drill lives in
[examples/governance/](examples/governance/) and runs the same way (`./check.sh`).

### 4.2 Health via actuator

Add `starter-actuator` (and optionally `starter-otel`) and configure its address,
then probe the component:

```bash
curl -s :9370/readyz | jq .        # components include iotdb:table and iotdb:tree
```

Stopping the IoTDB server makes the table indicator's `SHOW DATABASES` or the
tree indicator's `Ping` fail; starting it again restores the indicator. The probe
is deliberately outside the governance chain. A server that accepts connections
but stops responding makes the probe return a timeout after `ping-timeout`
(starter wall clock); the native call underneath keeps running in the background
and holds the borrowed session until the driver returns.

### 4.3 Observe a governed call

```bash
grep _app_iotdb_access app.log | tail -3
# db.system=iotdb db.operation=exec db.statement="CREATE TABLE ..." status=ok duration_ms=...
curl -s :9370/metrics | grep -E 'db.client.(operation.duration|attempt.duration|active_requests)'
```

An `Insert` has `db.operation=insert` and no `db.statement`; its tablet target
is not exposed by the client library's public API. Each `Rows.Next` is a
governed `db.operation=fetch` call, so fetch time and failures are visible
alongside the opening `query`; the promoted typed getters are local and emit
nothing.

### 4.4 Startup probe drill

Set `ping=true` on an instance and stop the server, then start the application.
The constructor's `HealthCheck` fails and startup aborts with
`failed to reach iotdb at <address>`; the client just created is destroyed. For
a table-model instance with `database` set, the database must already exist
before this probe can succeed. If the server does not respond instead of
refusing the connection, `HealthCheck` returns a timeout after `ping-timeout` and
aborts startup (starter wall clock); the native call underneath keeps running
until the driver returns.

### 4.5 Context and timeout drill

Give a `Query` a context with a short deadline. The deadline is converted to the
millisecond query timeout and sent with the query request, where only the server
enforces it; the client read has no deadline. For `Insert` and `Exec`, the
context is checked before the call; a slow server reply still runs to its native
timeout because those library methods accept no context. The tree `Ping`
context has no effect in upstream thrift (no socket timeout); `OpenSession` is
not bounded by `pool.connection-timeout`, and the cluster path has a connection
timeout of 0. Pool exhaustion is answered by `pool.wait-timeout`, not by the
call context.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot: `address is required` | None of `host`, `node-urls` or `service-name` set | Set `host`/`port`, `node-urls`, or `service-name`. |
| Boot: `host/port and node-urls are mutually exclusive` | Both address forms set | Keep one form. |
| Boot: `host ... must not include a port` | `host=127.0.0.1:6667` | Put the port in `port`. |
| Boot: `invalid node-urls entry` | Missing host/port, or the port is not numeric and in 1..65535 | Fix the `host:port` entries; bracket IPv6 addresses. |
| Boot: discovery backend or service not found | `service-name` set without a valid `discovery` bean, or the service resolves no endpoints | Cite an existing discovery bean; check the service name and backend snapshot. |
| Boot: `model` bind validation fails | Typo in `model`; rejected at bind time by the field's `expr` tag | Use `table` or `tree`. |
| Boot: TLS build error | Missing/unreadable CA, cert or key file; cert/key one-sided | Fix the files and set both cert and key for mTLS. |
| Session acquisition fails after boot | Table `database` does not exist, credentials are wrong, or the server is down | Create the table database first (an admin entry without `database` is a convenient way); check credentials and address. |
| `USE is not supported` | Application ran a `USE` statement through `Exec` or `Query` | Set `database` on the instance; tree model uses full paths. |
| Query tree: `unknown column name: temperature` | Tree result names are full measurement paths and the client adds `Time` | Read a name from `rows.GetColumnNames()`, accept a path suffix, or use a positional getter. |
| Query does not stop at the context deadline | The deadline is converted to the millisecond timeout in the request (server-side only; the client read has no deadline), so a slow native call can outlive it; the tree `Ping` context also has no effect in upstream thrift | Bound the server-side work and pool timeouts; see §2.2. |
| Startup or readiness probe times out | The server accepts the connection and stops responding; the starter returns a timeout after `ping-timeout` while the native call underneath stays in the background (tree Ping has no socket timeout and may block until the connection breaks) | Check the server and network; `ping-timeout` already bounds the probe return, raising it only changes the wait time. |
| `get session timeout` | Pool of `pool.max-active` sessions is exhausted | Raise `pool.max-active`, update `pool.wait-timeout`, and return sessions promptly; the query callback owns its session until it returns. |
| No spans or metrics | `starter-otel` is not imported | Import `starter-otel` and configure providers. |
| No `connpool.*` metrics | The native pools expose no statistics | Expected; use the server and operation signals. |
| Startup probe fails for table despite server up | `database` names a database that does not exist yet | Create it before startup or omit `database` on a bootstrap entry. |
| Example fails rerunning `CREATE DATABASE root...` | 2.0.10 tree parser does not accept `IF NOT EXISTS` here | Reset with `docker compose -p gs-iotdb-example down -v` (the smoke does this) or choose a fresh tree database name. |

---

## 6. Design Health

| Item | Value |
|---|---|
| Required inputs | one address form (`host`+`port`, `node-urls`, or `service-name`); credentials paired; the table `database` must exist at first session |
| External dependency | `github.com/apache/iotdb-client-go/v2` v2.0.10, Apache-2.0; verified with IoTDB 2.0.10 |
| Model surfaces | table `TableSessionPool` / `ITableSession`; tree `SessionPool` / `Session` |
| Intentional gaps | tree-specific shortcuts, pool statistics, in-flight cancellation for native calls such as insert/exec and tree Ping, client-side timeouts for the cluster path, live re-resolution after a discovery republish |
| Known traps | `USE` on a pooled session; tree result column names; table health uses a metadata query because the table session has no `Ping`; tree `Session.Close` closes the connection instead of returning it; `ping-timeout` is enforced by the starter wall clock while the timed-out native call may keep holding the borrowed session; `OpenSession` is not bounded by `pool.connection-timeout` |

The native pool's wait timeout bounds only waiting for a free session; the
standalone connect budget covers only dial and TLS handshake, not `OpenSession`,
and the cluster path has a connection timeout of 0. The probe's deadline is
enforced by the starter's own wall clock while the timed-out native call may
keep holding the borrowed session. The caller's context bounds
query execution only through the server-side timeout in the request and does not
interrupt in-flight native calls; the tree `Ping` context has no effect in
upstream thrift. These limits are properties of the client library's two
session interfaces, not starter choices.
