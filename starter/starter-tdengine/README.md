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
spring.tdengine.a.pool.max-active=8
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
  each statement (prepared statements' binding path included), and each
  statement's semantic identity declared for the resilience layer to emit (see
  [Observability](#observability)). A server reply that carries an error is
  blamed on the request, never on the endpoint: it never trips the breaker.
- **Pool metrics** — the `pool` block every pooled starter shares, and its
  water levels reported to the runtime's pool observer.
- **Websocket wire, zero CGO** — works against any TDengine ≥ 3.3.6 running
  taosAdapter; `wss://` DSNs or the `tls` block for TLS.

## Advanced Features

**Multiple clients** — configure additional entries and inject by name:

```properties
spring.tdengine.hot.dsn=root:taosdata@ws(10.0.0.1:6041)/power
spring.tdengine.cold.dsn=root:taosdata@ws(10.0.0.2:6041)/archive
```

**Custom driver** — replace client assembly (e.g. to pin a different wire
protocol or connection tuning) by providing your own `Driver` bean. The
starter registers the bundled `DefaultDriver` unconditionally; your bean
coexists with it and overrides nothing. Give it a name and every entry whose
`${driver}` key names it is built through it. An empty `driver` means the
single `Driver` bean in the container — fine only while the bundled
`DefaultDriver` is the only one; once your bean exists, an empty key is a
startup error, so set `spring.tdengine.<name>.driver` on every instance that
should use yours. The module registers its implementation; the config selects
which one is used. Register it in a package init (its constructor returns
`StarterTDengine.Driver`):

```go
func init() {
    gs.Provide(func() StarterTDengine.Driver {
        return restDriver{}
    }).Name("rest")
}
```

```properties
spring.tdengine.hot.driver=rest
```

## Observability

`driver-go` ships no instrumentation of its own. The starter therefore only **declares** what each statement is
(`driver.go`): the statement kind (`exec`/`query`/`prepare`), the `db.system`/`db.operation` labels, and the SQL as `db.statement`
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
  with no `Guarded*` helper to remember. `PrepareContext` is a guarded round too
  (it is a round trip of its own), and the statement it returns is guarded on
  every execution — the parameter-binding path is the high-throughput one for a
  time-series workload, so it must not be the unguarded one. One limit of that
  path: taosWS's statement type implements only the context-less `Exec`/`Query`
  pair (not `driver.StmtExecContext` / `driver.StmtQueryContext`), so
  `database/sql` falls back to them and the caller's context never reaches the
  driver; a timeout on the round does not reach the wire there. The limiter,
  breaker, fault layer and every emitted signal still apply, and the driver's
  own DSN `readTimeout` / `writeTimeout` bound the exchange.
* **A server error is an answer, not a fault.** An error carrying a server code
  (`*taoserrors.TaosError`) is the server's verdict on the statement — a syntax
  error, a missing table — and is marked as such before the round settles, so it
  is neither a failure streak nor breaker evidence. The driver's local errors
  (unknown/invalid-connection codes) stay faults. No finer split is made: the
  driver publishes no code table, and for the same reason no retry class is
  declared.
* **Not everything `database/sql` can express is available.** Super-table /
  schemaless writes stay raw SQL. The DSN names taosAdapter endpoint(s) and the
  driver owns failover between them, so there is no starter-level addressing:
  no `service-name`, no gs load balancer. taosWS ignores request contexts: the
  dial (`Connect`), `Ping` and every `ExecContext` / `QueryContext` /
  `PrepareContext` call only read the request ID from the context and never
  wait on its deadline, so neither `connect-timeout` nor a governance `timeout`
  rule can cut off an in-flight call. Exchanges are bounded by the driver's own
  DSN parameters (`readTimeout` / `writeTimeout`) and the websocket dialer's
  45s handshake timeout; the `ping` probe is bounded on the starter's own wall
  clock by `ping-timeout` (`HealthCheck` returns when it expires, while the
  driver call underneath ends at its own socket timeout). The `tls` block maps only what the driver can
  express: `tls.enabled` forces endpoints to `wss`, `tls.insecure-skip-verify` maps
  to the driver's `skipVerify`; the driver exposes no certificate hooks
  (`tls.ca-file`/`cert-file`/`key-file`/`server-name` are rejected at bind). Without
  `tls`, the `wss://` DSN and `skipVerify` param keep working as before.
* **Server version matters.** driver-go v3.8.2 needs TDengine ≥ 3.3.6.0 on the
  websocket path; an older server fails the startup ping (when `ping=true`) with
  the driver's version error, or surfaces it on first use otherwise.
