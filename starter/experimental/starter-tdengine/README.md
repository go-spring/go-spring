# starter-tdengine

[English](README.md) | [中文](README_CN.md)

`starter-tdengine` provides TDengine support for Go-Spring over the official
[driver-go](https://github.com/taosdata/driver-go) v3 **websocket driver**
(taosWS) — pure Go, no client library install, no CGO. The bean is a
`*sql.DB` pool: multi-instance clients with opt-in fail-fast startup pings,
per-statement observability and resilience at the connection seam, and
per-instance health indicators.

## Installation

```bash
go get go-spring.org/starter-tdengine
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-tdengine"
```

### 2. Configure

```properties
spring.tdengine.a.dsn=root:taosdata@ws(127.0.0.1:6041)/power
spring.tdengine.a.max-open-conns=8
```

The prefix names the implementation: every `spring.tdengine.<name>` entry is an
instance, with no `backend` discriminator.

### 3. Inject

```go
type Service struct {
    Client *StarterTDengine.Client `autowire:"a"`
}
```

### 4. Use

```go
_, err := s.Client.ExecContext(ctx,
    "INSERT INTO power.d001 USING power.meters TAGS('beijing') VALUES (NOW, 10.5)")
rows, err := s.Client.QueryContext(ctx, "SELECT COUNT(*) FROM power.meters")
```

The wrapper embeds the raw `*sql.DB`, so the whole `database/sql` method set —
`Query/Exec/BeginTx/PingContext` and the rest — is promoted unchanged.

## Core Features

- **Multi-instance clients** — every `spring.tdengine.<name>` entry is its own
  bean with independent settings.
- **Fail-fast startup ping + health indicator** — an opt-in `PingContext` at boot
  (`ping=true`; off by default, so a server not up yet does not block startup) and
  a `tdengine:<name>` indicator for `starter-actuator` (`health=false` to skip it).
- **Per-statement resilience + observability** — statements flow through a
  guarded driver.Conn: rate limiting, circuit breaking and fault injection around
  each statement, and each statement's semantic identity declared for the
  resilience layer to emit (see [Observability](#observability)).
- **Websocket wire, zero CGO** — works against any TDengine ≥ 3.3.6 running
  taosAdapter; `wss://` DSNs for TLS.

## Advanced Features

**Multiple clients** — configure additional entries and inject by name:

```properties
spring.tdengine.hot.dsn=root:taosdata@ws(10.0.0.1:6041)/power
spring.tdengine.cold.dsn=root:taosdata@ws(10.0.0.2:6041)/archive
```

**Custom driver** — replace client assembly (e.g. to pin a different wire
protocol or connection tuning) by providing your own `Driver` bean. The
`Driver` is an optional container bean: every entry under `spring.tdengine`
is built through it (or through the bean named by that entry's `${driver}` key),
and the starter falls back to its bundled `DefaultDriver` when none is provided. Register it in a package init (its constructor returns
`StarterTDengine.Driver`):

```go
func init() {
    gs.Provide(func() StarterTDengine.Driver {
        return restDriver{}
    })
}
```

## Observability

`driver-go` ships no instrumentation of its own. The starter therefore only **declares** what each statement is
(`observe.go`): the statement kind (`exec`/`query`), the `db.system`/`db.operation` labels, and the SQL as `db.statement`
span/log detail (truncated to 512 bytes). The signals themselves are **emitted by the resilience layer** — the one point
on the executor chain that sees a whole call, retries included. Beside the call-level `db.client.operation.duration`
histogram, every call also reports an attempt-level `db.client.attempt.duration` one, and an access log tagged
`_app_tdengine_access`. All of it is a no-op unless `starter-otel` installs providers.

## Design Notes

* **The DSN is kept whole on purpose.** `dsn` is the driver's unified format
  (`user:pass@ws(host:port)/db`), not decomposed into host/port/user fields, so
  the driver's own parameter surface (`?readTimeout=…`) passes through unchanged.
* **TDengine has no transactions.** The promoted `Begin`/`BeginTx` delegate to the
  driver, which reports that — do not build on `database/sql` transactions.
* **Guarding is at the driver connection.** Rate limiting, circuit breaking and
  fault injection wrap every `ExecContext`/`QueryContext` on every pooled
  connection, so every caller — including an ORM layered on the pool — is covered,
  with no `Guarded*` helper to remember.
* **Not everything `database/sql` can express is available.** STMT parameter
  binding is not modeled (use the SDK directly when needed) and super-table /
  schemaless writes stay raw SQL. The DSN names a single taosAdapter, so there is
  no connection-level load balancing.
* **Server version matters.** driver-go v3.8.2 needs TDengine ≥ 3.3.6.0 on the
  websocket path; an older server fails the startup ping (when `ping=true`) with
  the driver's version error, or surfaces it on first use otherwise.
