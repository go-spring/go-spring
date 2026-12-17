# starter-iotdb

[English](README.md) | [中文](README_CN.md)

`starter-iotdb` wires Apache IoTDB into Go-Spring with the official
[iotdb-client-go](https://github.com/apache/iotdb-client-go) v2 client. One
config family and one injectable `*StarterIoTDB.Client` serve both IoTDB data
models:

- **table** (`model=table`, the default): relational tables, the native
  `TableSessionPool`, and relational tablets built with
  `client.NewRelationalTablet`.
- **tree** (`model=tree`): time-series paths, the native `SessionPool`, and
  time-series tablets built with `client.NewTablet`.

Each `spring.iotdb.<name>` entry is an independent bean with its own native
session pool. The starter adds a Driver seam, TLS, an opt-in startup probe, a
per-instance health indicator, and governed `Insert` / `Exec` / `Query` calls.

## Installation

```bash
go get go-spring.org/starter-iotdb
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-iotdb"
```

### 2. Configure

```properties
spring.iotdb.table.model=table
spring.iotdb.table.host=127.0.0.1
spring.iotdb.table.username=root
spring.iotdb.table.password=root
spring.iotdb.table.database=iotdb

spring.iotdb.tree.model=tree
spring.iotdb.tree.host=127.0.0.1
spring.iotdb.tree.username=root
spring.iotdb.tree.password=root
```

`port` defaults to `6667`. For a cluster or double-live deployment, use
`node-urls=host1:6667,host2:6667` instead of `host`/`port`; the two address forms
are mutually exclusive. Each `node-urls` entry needs a non-empty host and a
numeric port in 1..65535; validation happens at bind time. The prefix names the
implementation: every
`spring.iotdb.<name>` entry is an instance, with no `backend` discriminator.

The table model selects its database through `database`; create that database
before the instance first opens a session (the example uses an admin instance
for this). The tree model addresses data through its paths and normally leaves
`database` empty.

### 3. Inject

```go
import StarterIoTDB "go-spring.org/starter-iotdb"

type Service struct {
    Table *StarterIoTDB.Client `autowire:"table"`
    Tree  *StarterIoTDB.Client `autowire:"tree"`
}
```

### 4. Use

The two models share the same client API; the configured `model` decides which
native session pool runs behind it. A tablet is built with the constructor of
its model:

```go
// Table model: a relational tablet and its table.
tablet, err := client.NewRelationalTablet("readings", []*client.MeasurementSchema{
    {Measurement: "device", DataType: client.STRING},
    {Measurement: "temperature", DataType: client.DOUBLE},
}, []client.ColumnCategory{client.TAG, client.FIELD}, 1)
// ... set timestamps and values, then RowSize = 1
err = s.Table.Insert(ctx, tablet)

// Tree model: a time-series tablet and its device path.
treeTablet, err := client.NewTablet("root.iotdb_smoke.d1",
    []*client.MeasurementSchema{{Measurement: "temperature", DataType: client.DOUBLE}}, 1)
// ... set timestamps and values, then RowSize = 1
err = s.Tree.Insert(ctx, treeTablet)
```

SQL runs through `Exec`, and a query hands the result set to a callback while
the borrowed session is still checked out:

```go
err = s.Table.Exec(ctx,
    "CREATE TABLE IF NOT EXISTS readings (device STRING TAG, temperature DOUBLE FIELD)")
err = s.Tree.Exec(ctx,
    "CREATE TIMESERIES root.iotdb_smoke.d1.temperature WITH DATATYPE=DOUBLE, ENCODING=PLAIN")

err = s.Table.Query(ctx, "SELECT temperature FROM readings", func(ds *client.SessionDataSet) error {
    for {
        ok, err := ds.Next()
        if err != nil {
            return err
        }
        if !ok {
            return nil
        }
        value, err := ds.GetDouble("temperature")
        if err != nil {
            return err
        }
        _ = value
    }
})
```

The starter closes the result set and returns the session after the callback
returns. Do not retain the result set beyond the callback.

## Core Features

- **Both IoTDB data models** — `model=table` and `model=tree` share one config
  family, one bean type and one lifecycle; `model` is fixed for an instance.
- **Multi-instance clients** — every `spring.iotdb.<name>` entry is its own bean
  with independent address, credentials, database and pool settings.
- **Native session pools** — one `TableSessionPool` or `SessionPool` per
  instance, with size, connection timeout, wait timeout and RPC compression.
- **Driver seam** — the bundled `DefaultDriver` builds the pool selected by
  `model`; an application can contribute its own `Driver` bean.
- **Fail-fast startup probe + health indicator** — an opt-in `HealthCheck` at
  boot (`ping=true`; off by default) and an `iotdb:<name>` indicator for
  `starter-actuator` (`health=false` to skip it).
- **Governed operations** — `Insert`, `Exec` and `Query` run through the
  resilience executor: rate limiting, circuit breaking, fault injection and
  retries are configured by the shared governance rules. Server errors are
  answers, not endpoint failures.
- **TLS** — the shared `tls` block enables client TLS and optional mutual TLS.
- **Cluster endpoints** — `node-urls` passes a list of RPC endpoints to the
  client's cluster/double-live mode.

## Observability

The starter only declares each operation: `db.system=iotdb`, the operation word
(`insert`, `exec`, `query`), and the SQL statement as span/log detail. The
resilience layer emits the client span, `db.client.operation.duration` and
`db.client.attempt.duration` histograms, the in-flight
`db.client.active_requests` counter, and one access log tagged
`_app_iotdb_access`. Spans and metrics are no-ops unless `starter-otel` installs
providers; the access log is written by the log package. A tablet insert has no
SQL detail because the client library does not expose the target name through
its public tablet API.

`HealthCheck` bypasses the governance chain: the readiness probe must reflect
the backend, not a limiter or an open circuit, and must not feed operation
metrics or breaker statistics.

## Design Notes

* **Two models, one wrapper.** The two IoTDB data models use different session
  types and different release operations. The starter owns that difference in
  its private adapters and keeps one `*Client` type for applications.
* **Session ownership.** The table-model session is returned with its `Close`;
  the tree-model session is borrowed and returned with `SessionPool.PutBack`
  (`Session.Close` would close the connection). A query result set keeps the
  borrowed session until the callback finishes; the starter closes the set and
  returns the session for you.
* **One operation, one session.** Every `Insert`, `Exec` and `Query` acquires a
  session and returns it when the attempt finishes. A retry acquires a fresh
  session.
* **Context limits.** The client library's insert and non-query methods take no
  context; the starter checks the context before starting one. Queries and the
  tree-model Ping receive the deadline-derived timeout. Waiting for a free
  session is bounded by the pool's wait timeout, and the standalone connect by
  its connection timeout; the cluster `node-urls` path uses the library's own
  connect behaviour. The context does not cancel a native call already in
  flight.
* **`USE` is refused.** `Exec` and `Query` reject a session-scoped `USE` at any
  statement boundary, including after SQL comments or a semicolon; words inside
  comments and quoted text are not statements. A session is borrowed for one
  operation and returned to the pool, so a session-scoped `USE` would not apply
  to the next call or could leak into another borrower. Set `database` on the
  instance instead.
* **Tree-model scope.** The common API covers SQL, tablet inserts, health and
  close. Tree-specific shortcuts such as `InsertRecord` / `InsertRecords`,
  aligned tablets, `DeleteData` and time-zone setters are not wrapped; SQL
  through `Exec` remains available. The tree session's insertion call lets the
  client library sort the tablet (`InsertTablet(tablet, false)`).
* **Tree result names.** A tree-model query result carries the client's `Time`
  column and the server's measurement names, which are full paths. Use
  `GetColumnNames` and the returned name, or a positional getter, for the tree
  model.
* **No service discovery, no pool metrics.** The client library owns
  endpoint selection through `node-urls`; the starter does not integrate
  Go-Spring discovery. The native pools expose no statistics, so the starter
  registers no `connpool` metrics.
* **Supported operations.** Tablet inserts and result reading are shaped by the
  `iotdb-client-go` v2 APIs; the semver of that module is the API boundary for
  the starter. This module targets IoTDB 2.0.x and is exercised by its example
  against IoTDB 2.0.10.

See [USAGE.md](USAGE.md) for the complete configuration reference, lifecycle
details and troubleshooting.

## Example

The [example](example/) is a self-asserting smoke application: it creates
table-model and tree-model instances against a local IoTDB 2.0.10, writes a
tablet through each, reads both rows back and checks the health route. Its
`admin` entry has a one-session, no-database pool and verifies that commented
`USE` statements are rejected without changing the reused session. It is built
and tested as its own module.

```bash
cd starter/starter-iotdb/example
docker compose -p gs-iotdb-example up -d
go run .
# prints: IoTDB round trip OK: table=21.5 tree=22.5
docker compose -p gs-iotdb-example down -v
```

`check.sh` runs the same flow with the repository's smoke helpers and tears the
container down afterwards.
