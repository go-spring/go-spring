# starter-discovery-zookeeper

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 2** — Verified by hand against ZooKeeper 3.9; no CI job. See the [control-plane support matrix](../SUPPORT.md).


`starter-discovery-zookeeper` adapts ZooKeeper as a service registry: each configured
ensemble becomes ONE backend bean that serves both halves of the naming idiom — the write
side (registering the **current instance** as an ephemeral znode) and the read side (a
`cloud/discovery` backend for resolving other instances). It is the Go-Spring equivalent of
Spring Cloud's `ServiceRegistry` + `DiscoveryClient`, backed by ephemeral znodes.

Use it for **VM / bare-metal / hybrid** deployments where the platform does not register
instances for you. In **pure Kubernetes** you would not use this starter at all: the
platform already registers every Pod behind a Service, so you discover peers with
[starter-discovery-k8s](../starter-discovery-k8s) — the family's
discovery-only backend — and register nothing.

This starter publishes a **plain instance** (any transport — HTTP, gRPC, ...) to ZooKeeper.
RPC-framework provider registration stays framework-native and is out of scope (see
[starter/DESIGN §3](../DESIGN.md)).

## Named Entries, One Bean Per Center

Configuration is **named entries**: one `spring.discovery.<name>.*` entry per
ZooKeeper ensemble, claimed by this starter through `backend=zookeeper`. There is no default
or unnamed entry — the name is the bean name. Each entry becomes ONE backend bean named
`<name>` implementing BOTH `registration.Registry` (write) and `discovery.Discovery` (read),
sharing the entry's session and base-path:

```properties
spring.discovery.bz.backend=zookeeper
spring.discovery.bz.servers=10.1.0.1:2181,10.1.0.2:2181
spring.discovery.dr.backend=zookeeper
spring.discovery.dr.servers=10.2.0.1:2181   # a second ensemble, bean dr
```

Two entries = one registration fanned out to two ensembles; entries across backends
(zookeeper + nacos, ...) mix freely in one app.

## Registration Is Owned by starter-discovery

Importing this starter imports the registration core
([cloud/discovery](../../cloud/discovery)) transitively: a single `discoveryServer` `gs.Server`
collects ALL discovery beans — across ALL backends — and registers the instance into EVERY
configured center once the app is ready, deregisters from all of them as shutdown begins
(via `PreStop`), and broadcasts `UpdateWeight`. Any registration failure shuts the application down with an
error, so the centers can never split consumers' views.

Registration intent is `spring.registration.service-name` (plus `spring.registration.addr`), shared
by all centers. A pure consumer app configures connection entries only and registers nothing.

## Installation

```bash
go get go-spring.org/starter-discovery-zookeeper
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-discovery-zookeeper"
```

### 2. Configure the ZooKeeper ensemble and the instance

```properties
# One ensemble = one named entry (backend selects this starter; servers is required).
spring.discovery.main.backend=zookeeper
spring.discovery.main.servers=127.0.0.1:2181
spring.discovery.main.session-timeout=10s
spring.discovery.main.base-path=/services

# The instance to advertise (backend-agnostic, shared by every center).
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1
```

That is all: on startup the instance is written into every configured entry as an
**ephemeral znode** whose lifetime is tied to that entry's session; on shutdown the nodes
are deleted. If the process dies the sessions expire and ZooKeeper removes the nodes on its
own.

## Discovery

Consumers cite the **bean name** of an entry — no discovery-specific keys exist. The bean is
lazy on the read side: an app that never cites it never pays for the discovery half.

```properties
spring.discovery.main.backend=zookeeper
spring.discovery.main.servers=127.0.0.1:2181
spring.http-client.instances.users.discovery=main
```

Read and write share the entry's base-path, so they can never diverge. Health is derived
from znode liveness: an instance is an ephemeral znode that ZooKeeper removes when the
registry's session dies, so every node found is a live instance — no probing protocol is
needed. An optional `scheme` metadata key on the registered instance carries transport
selection.

## Configuration

Connection, bound per entry under `spring.discovery.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `backend` | (required) | Implementation of the entry; must be `zookeeper` to select this starter. |
| `servers` | (required) | Ensemble members. |
| `session-timeout` | `10s` | Session timeout; ephemeral nodes survive as long as the session. |
| `base-path` | `/services` | Persistent parent znode under which service directories are created. |
| `username` | (empty) | Digest-auth username; enables auth when set. |
| `password` | (empty) | Digest-auth password. |
| `tls.enabled` | `false` | Turns TLS on for the connections to the ensemble; off keeps ZooKeeper's plain TCP transport. |
| `tls.cert-file` / `tls.key-file` | (empty) | Client key pair (PEM) presented when the ensemble requires client certificates. |
| `tls.ca-file` | (empty) | PEM bundle of root CAs used to verify the ensemble's servers; empty uses the host's default root set. |
| `tls.server-name` | (empty) | Name verified against the server certificate; empty verifies the dialed host. |
| `tls.insecure-skip-verify` | `false` | Skips server certificate verification. Local testing only. |

The `tls` block is mapped into the zk library's dialer in one place, so the keys stay the same
whatever the library calls its options; every reconnection the library makes uses it too.

Instance, bound under `spring.registration` (backend-agnostic — switching discovery backends is
a blank-import swap, not a config migration):

| Key | Default | Description |
| --- | --- | --- |
| `service-name` | (empty) | Logical name to publish; setting it is the registration intent. |
| `addr` | (required when registering) | Connectable `host:port` advertised to clients. |
| `id` | (empty) | Instance id override; empty derives a stable one from `service-name` + `addr`. |
| `weight` | `100` | Load-balancing weight stored with the instance. |
| `metadata.*` | (none) | Arbitrary key/value attributes stored with the instance. |

The instance is stored as JSON (`service_name`, `addr`, `weight`, `metadata`) at
`<base-path>/<service-name>/<id>`, so a discovery backend listing the same base path can
reconstruct an `Endpoint`.

## How It Works

- Each entry's backend bean is constructed eagerly: it dials the ensemble (probing it — an
  `Exists` call blocks until the session connects — so an unreachable ZooKeeper fails
  startup) and owns the entry's session, both halves sharing it.
- The `discoveryServer` from the cloud/governance/controlplane/registration core collects every backend's registry,
  waits for readiness, then `Register`s the instance into each center: it creates the
  persistent parent directories on demand and writes the instance as an **ephemeral** leaf
  znode.
- On shutdown `PreStop` deregisters from every center (deletes the znodes) before the
  pre-stop delay, so discovery removes the instance while in-flight requests keep being
  served. `Stop` deregisters again as an idempotent fallback. If the process crashes, the
  sessions expire and ZooKeeper removes the nodes automatically.

## Smoke Test

[examples/basic/check.sh](examples/basic/check.sh) runs the unit tests, then — if Docker is available —
starts a ZooKeeper node, boots [examples/basic/](examples/basic/main.go) (which registers, lists the
znodes back, then SIGTERMs itself so the deregister path runs), and asserts the instance
appeared. It is skipped gracefully without Docker.

### Runtime weight adjustment

`Server.UpdateWeight(ctx, weight)` (on the `discoveryServer` bean) re-advertises this
instance with a new weight in EVERY center without deregistering: consumers (loadbalance
pools) pick the new value up on their next discovery snapshot — one watch push cycle. A
weight of 0 drains the instance (no traffic, still registered), which is the standard
zero-downtime rotation step before shutdown. Operators can also edit the registered weight
directly at a registry; the effect is identical there.
### Log tag

Runtime logs from this module carry the tag `_app_discovery_zookeeper` (zookeeper discovery). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.discovery_zookeeper.type=Logger
logger.discovery_zookeeper.level=WARN
logger.discovery_zookeeper.tag=_app_discovery_zookeeper
```
