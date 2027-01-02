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

// Guarded query path: the handle is curated (ctx-first, no raw escape hatch)
var msg string
err = s.Client.Query("SELECT message FROM demo.greetings WHERE id = ?", 1).
    Scan(ctx, &msg)
```

## Core Features

- **Multi-instance clients** — every `spring.cassandra.<name>` entry is its own
  bean with independent settings.
- **Fail-fast startup probe + health indicator** — an opt-in `HealthCheck` (a `system.local`
  scan) at boot (`ping=true`; off by default) and a `cassandra:<name>` indicator for
  `starter-actuator` (`health=false` to skip it), both delegating to the same implementation.
- **Guarded Exec** — synchronous statements and batches route through the
  governance executor; the guarded `Query` wrapper covers `Iter`/`Scan` too and
  keeps every configurator on the guarded path. `Iter` returns a governed
  `*Iterator` that fetches every further page as its own governed call, so
  paging is covered as well (one limiter charge, breaker sample and span per
  page).
- **Contact points** — the seed list bootstraps the driver's own topology
  discovery; entries may carry ports (`host:9042`), and a missing port uses
  `port` (default 9042). The seed list comes from `hosts` or from a
  `service-name` resolved through service discovery.

## Observability

`gocql` ships no official OpenTelemetry instrumentation. The starter therefore declares what each
statement is (in the guarded layer's `op`): the operation name, the `db.system`/`db.operation` labels, and the CQL text as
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

**Service discovery** — instead of `hosts`, give the entry a service name and
the discovery backend that resolves it:

```properties
spring.cassandra.main.service-name=cassandra
spring.cassandra.main.discovery=static
# optional: narrow to one transport scheme
# spring.cassandra.main.scheme=tls
```

The service is resolved at construction into the session's contact points
(disabled endpoints are skipped); gocql then owns topology from the ring's
gossip. This is seed resolution, not load balancing: direct-mode contact points
are fixed at construction and node churn is the ring's business. If the entry
address itself must change at runtime, use proxy mode — there the entry is
re-resolved on every topology refresh, so a discovery snapshot (or DNS) change
reaches the driver without a session rebuild. With both `hosts`
and `service-name` set, in-process discovery wins and `hosts` is ignored with a
warning; in mesh mode the sidecar owns discovery, so `service-name` is ignored
and `hosts` must carry the sidecar's address.

**Proxy entry (proxy mode)** — when `hosts` (or the single endpoint resolved
from `service-name`) names a proxy rather than Cassandra
nodes (a VIP, a gateway, Stargate/cql-proxy), set `proxy=true`:

```properties
spring.cassandra.main.hosts=cassandra-proxy:9042
spring.cassandra.main.proxy=true
```

Without it the driver gets the cluster's internal node addresses from gossip
(`system.local` / `system.peers`), which the application cannot reach — the
symptom is endless reconnects and nodes marked down. With it, every address the
driver discovers is rewritten to the configured entry. `proxy` is a static
declaration, never changing at runtime; `proxy=true` requires exactly one
contact point — one `hosts` entry, or exactly one endpoint resolved from
`service-name` (several proxy instances converge on one VIP/DNS name). Which
of the two sources supplies that entry is orthogonal: the user states whether
it is a proxy, and it is never inferred from the source.

The bundled `DefaultDriver` sets `HostSelectionPolicy` to
`TokenAwareHostPolicy(RoundRobinHostPolicy())`: a statement carrying routing
information (partition key/token) goes straight to a replica that owns it,
while statements without it and failover fall back to RoundRobin. A custom
`Driver` may replace `HostSelectionPolicy` (see "Custom driver"
below). Through a plain L4 proxy the proxy forwards each connection to a node
of its choosing, so even a node chosen by token-aware routing loses its data
locality; correctness is not affected.

**Custom driver** — replace session assembly (e.g. to set a
different HostSelectionPolicy, such as a shard-aware Scylla driver) by
providing your own
`Driver` as a named container bean and point the entries at it. The starter
always registers its bundled `DefaultDriver`; an empty `${driver}` key means the
single `Driver` bean in the container, so once your own bean coexists with it,
leaving the key empty is a startup ambiguity error. Name your bean and set
`spring.cassandra.<name>.driver` on every entry that should be built through it:

```go
func init() {
    gs.Provide(func() StarterCassandra.Driver { return scyllaDriver{} }).Name("scylla")
}
```

```properties
spring.cassandra.main.driver=scylla
```
