# starter-discovery-etcd

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against etcd 3.5 by the real-backend smoke suite. See the [control-plane support matrix](../SUPPORT.md).


`starter-discovery-etcd` registers the **current instance** into an etcd cluster —
the provider-side counterpart to Go-Spring's client-side discovery
(`cloud/discovery`) — **and** provides the consumer-side etcd discovery
backend, so one starter serves both halves of the naming idiom. It is the
Go-Spring equivalent of Spring Cloud's `ServiceRegistry` + `DiscoveryClient`,
backed by etcd leases.

Use it for **VM / bare-metal / hybrid** deployments where the platform does not
register instances for you. In **pure Kubernetes** you would not use this
starter at all: the platform already registers every Pod behind a Service, so
you discover peers with [starter-discovery-k8s](../starter-discovery-k8s) — the family's
discovery-only backend — and
register nothing.

This starter publishes a **plain instance** (any transport — HTTP, gRPC, ...) to
etcd. RPC-framework provider registration stays framework-native and is out of
scope (see [starter/DESIGN §3](../DESIGN.md)).

## Model

Configuration is a **capability table with a `backend` value** (the same
shape as `spring.lock` / `spring.gorm`): each `spring.discovery.<name>.*`
entry whose `backend` is `etcd` describes ONE etcd cluster and becomes ONE
backend bean named `<name>` that implements BOTH the write side
(`registration.Registry`) and the read side (`discovery.Discovery`), sharing
the entry's client and key prefix. There is no default/unnamed entry.

Registration itself is owned by the [cloud/discovery](../../cloud/discovery)
core (imported transitively): its single `discoveryServer` `gs.Server` collects
the discovery beans of **every** configured center — across backends — and
registers the instance into all of them once the app is ready, deregisters from
all on shutdown, and broadcasts `UpdateWeight`. Configure two entries (two
with `backend=etcd`, or one etcd + one zookeeper, ...) plus
`spring.registration.service-name` and you get dual/multi registration with
zero extra config — the Dubbo-style default. One name is one entry across all
backends, so names cannot collide between them.

The starter opens no port: the exported `gs.Server` exists purely so
registration plugs into the server lifecycle — the instance is published **once
the application is ready** and deregistered **as shutdown begins** (via
`PreStop`), so discovery stops handing it out before it actually stops serving.
That ordering is what makes a rolling restart lossless.

## Installation

```bash
go get go-spring.org/starter-discovery-etcd
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-discovery-etcd"
```

### 2. Configure the etcd clusters and the instance

```properties
# One entry per etcd cluster; "main" is the instance name (your choice).
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379
spring.discovery.main.ttl=15s
spring.discovery.main.key-prefix=/services/

# A second entry = a second center = dual registration (zero extra config).
# spring.discovery.dr.backend=etcd
# spring.discovery.dr.endpoints=10.9.0.1:2379

# The instance to advertise (backend-agnostic, shared by every center).
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1
```

That is all: on startup the instance is written into **every** configured
cluster under a **lease** and kept alive by a background keep-alive; on shutdown
the leases are revoked and the keys removed. If the process dies the leases
expire after roughly `ttl` and etcd deletes the keys on its own. A client
elsewhere resolves it by reading the same key prefix.

## Configuration

### Registering (this instance)

Connection, bound per entry under `spring.discovery.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `backend` | (required) | Implementation to use; `etcd` for this starter. An entry without `backend` fails startup with `backend is required`; an entry naming another backend is never validated against this table. |
| `enabled` | `true` | Set `false` to turn the entry off without deleting it: no client, no registration, no discovery, no health indicator. |
| `endpoints` | (required) | etcd cluster nodes. |
| `username` | (empty) | Auth username; empty for anonymous clusters. |
| `password` | (empty) | Auth password. |
| `dial-timeout` | `5s` | Bounds the initial connect; the startup probe (when `ping=true`) is bounded by `ping-timeout`. |
| `ttl` | `15s` | Lease duration; the registry keeps it alive while up. Rounded up to whole seconds. |
| `key-prefix` | `/services/` | Prepended to every key so apps can share a cluster. |
| `tls.*` | (off) | Optional client TLS (`enabled`, `cert-file`, `key-file`, `ca-file`). |
| `ping` | `false` | Startup connectivity probe: one `Status` against the first endpoint, run by the capability constructor. Off by default so a cluster that is not up yet does not block boot. |
| `ping-timeout` | `1500ms` | Budget of the `ping` startup probe. |
| `health` | `true` | Whether the capability contributes a `health.Indicator` for this block (readiness/startup via starter-actuator). |

Each enabled entry becomes ONE backend bean `<name>` — one client, one
lifecycle (a startup probe only when `ping=true`); both halves of the naming
idiom share them, so read and write can never diverge. **Registration
activates only when `spring.registration.service-name` is set**; a
consumer-only app omits that key and registers nothing.

Instance, bound under `spring.registration` (describes the instance itself,
shared by every configured center, independent of the discovery backend):

| Key | Default | Description |
| --- | --- | --- |
| `service-name` | (required) | Logical name to publish; the same name clients resolve. |
| `addr` | (required) | Connectable `host:port` advertised to clients. |
| `id` | (empty) | Instance id override; empty derives a stable one from `service-name` + `addr`. |
| `weight` | `100` | Load-balancing weight stored with the instance. |
| `metadata.*` | (none) | Arbitrary key/value attributes stored with the instance. |

Each `spring.discovery.<name>` entry exposes a health indicator named
`discovery-etcd:<name>` (disable it with `health=false`).

The instance is stored as JSON (`service_name`, `addr`, `weight`, `metadata`) at
`<key-prefix><service-name>/<id>`, so a discovery backend reading the same prefix
can reconstruct an `Endpoint`.

### Discovering (other instances)

Discovery needs **no configuration of its own**: each entry's bean IS a
`cloud/discovery` backend under the bean name `<name>`. Client starters
cite that name:

```properties
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379
spring.discovery.dr.backend=etcd
spring.discovery.dr.endpoints=10.9.0.1:2379
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080
# discovery: cite the entry's bean name, nothing to configure
spring.http-client.instances.users.discovery=main
```

The discovery bean is lazy — a pure provider that never resolves anything
never pays for it. A **pure consumer** configures ONLY connection entries and
registers nothing: registration activates only when
`spring.registration.service-name` is set.

```properties
# consumer-only app: connection entries, no service-name/addr, registers nothing
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379
spring.http-client.instances.users.discovery=main
```

Multi-cluster discovery is now just multiple entries: discover from `dr`
while registering into `main` and `dr` — or from an entry you never
register into at all.

Health is
derived from key liveness: an instance key only exists while its lease is alive,
so every key found is a live instance — no probing protocol is needed. An
optional `scheme` metadata key on the registered instance carries transport
selection, mirroring the nacos adapter.

## How It Works

- For each enabled `spring.discovery.<name>` entry with `backend=etcd` the
  starter builds ONE backend bean (`<name>`) holding the cluster's client and
  both halves of the naming idiom. With `ping=true` it probes the cluster (a
  `Status` call) so an unreachable etcd fails startup, once per entry.
- The `discoveryServer` from the [cloud/governance/controlplane/registration](../../cloud/governance/controlplane/registration) core
  (transitively imported) collects every backend's registry — across all
  backends — and waits for readiness, then `Register`s the instance into every
  center: it grants a **lease** per center, writes the key under that lease,
  and keeps the lease alive with a background keep-alive. If a lease dies
  server-side, the registry re-registers, retrying every second — the entry comes back
  without operator action.
- On shutdown `PreStop` deregisters the instance from every center (stops the
  keep-alives and revokes the leases, deleting the keys) before the pre-stop
  delay, so discovery removes it while in-flight requests keep being served.
  `Stop` deregisters again as an idempotent fallback. If the process crashes,
  the leases expire and etcd removes the keys automatically.

## Smoke Test

[examples/basic/check.sh](examples/basic/check.sh) runs the unit tests, then — if Docker is
available — starts an etcd node, boots [examples/basic/](examples/basic/main.go) (which
registers, reads the keys back, then SIGTERMs itself so the deregister path
runs), and asserts the instance appeared. It is skipped gracefully without
Docker.


### Runtime weight adjustment

`Server.UpdateWeight(ctx, weight)` re-advertises this instance with a new
weight without deregistering: consumers (loadbalance pools) pick the new value
up on their next discovery snapshot — one refresh cycle. A weight of 0
drains the instance (no traffic, still registered), which is the standard
zero-downtime rotation step before shutdown. Operators can also edit the
registered weight directly at the registry; the effect is identical.
### Log tag

Runtime logs from this module carry the tag `_app_discovery_etcd` (etcd discovery). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.discovery_etcd.type=Logger
logger.discovery_etcd.level=WARN
logger.discovery_etcd.tag=_app_discovery_etcd
```
