# starter-cassandra

[English](README.md) | [中文](README_CN.md)

`starter-cassandra` provides Cassandra / ScyllaDB support for Go-Spring on
the official [gocql](https://github.com/gocql/gocql) driver (both speak the
CQL native protocol): multi-instance session beans with opt-in fail-fast
startup probes, a resilience-guarded `Exec` helper, per-instance health indicators,
optional PasswordAuthenticator and TLS.

## Installation

```bash
go get go-spring.org/starter-cassandra
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-cassandra"
```

### 2. Configure

```properties
spring.cassandra.a.hosts=127.0.0.1
spring.cassandra.a.keyspace=demo
spring.cassandra.a.consistency=local-quorum

# Auth + TLS (optional)
# spring.cassandra.a.username=cassandra
# spring.cassandra.a.password=cassandra
# spring.cassandra.a.tls.enabled=true
# spring.cassandra.a.tls.ca-file=/etc/certs/ca.pem
```

The prefix names the implementation: every `spring.cassandra.<name>` entry is
an instance, with no `backend` discriminator.

### 3. Inject

```go
type Service struct {
    Client *StarterCassandra.Client `autowire:"a"`
}
```

### 4. Use

```go
// Guarded path: resilience (rate limit / circuit breaking). The statement's
// span, metrics and access log are declared here and emitted by the resilience layer.
err := s.Client.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (?, ?)", 1, "hello")

// Full query power through the wrapped session
var msg string
err = s.Client.Query("SELECT message FROM demo.greetings WHERE id = ?", 1).
    WithContext(ctx).Scan(&msg)
```

## Core Features

- **Multi-instance clients** — every `spring.cassandra.<name>` entry is its own
  bean with independent settings.
- **Fail-fast startup probe + health indicator** — an opt-in `HealthCheck` (a `system.local`
  scan) at boot (`ping=true`; off by default) and a `cassandra:<name>` indicator for
  `starter-actuator` (`health=false` to skip it), both delegating to the same implementation.
- **Guarded Exec** — synchronous statements and batches route through the
  governance executor; the guarded `Query` wrapper covers `Iter`/`Scan` too and
  keeps every configurator on the guarded path, while page fetches inside the
  returned iterator stay outside the guard (statement-level fidelity, like the
  database/sql starters).
- **Cluster discovery** — the contact-point list bootstraps the driver's own
  topology discovery; entries may carry ports (`host:9042`).

## Observability

`gocql` ships no official OpenTelemetry instrumentation. The starter therefore declares what each
statement is (`observe.go`): the operation name, the `db.system`/`db.operation` labels, and the CQL text as
`db.statement` span/log detail. The signals themselves are emitted by the resilience layer — the one point on the
executor chain that sees a whole call, retries included — so beside the call-level `db.client.operation.duration`
histogram every call also reports an attempt-level `db.client.attempt.duration` one, and an access log tagged
`_app_cassandra_access`. All of it is a no-op unless `starter-otel` installs providers.

## Advanced Features

**Multiple clients** — configure additional entries and inject by name:

```properties
spring.cassandra.main.hosts=10.0.0.1,10.0.0.2
spring.cassandra.main.keyspace=prod
spring.cassandra.analytics.hosts=10.0.1.1
```

**Custom driver** — replace session assembly (e.g. to pin a
HostSelectionPolicy or shard-aware Scylla driver) by providing your own
`Driver` as an optional container bean. Every entry under `spring.cassandra` is
built through it (or through the bean named by that entry's `${driver}` key);
when none is present the starter falls back to its bundled `DefaultDriver`:

```go
func init() {
    gs.Provide(func() StarterCassandra.Driver { return scyllaDriver{} })
}
```
