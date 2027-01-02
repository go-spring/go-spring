# starter-discovery-nacos

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against Nacos 2.4.3, 3.2.2 and Polaris (Nacos-compatible) by the real-backend smoke suite, including namespace isolation. See the [control-plane support matrix](../SUPPORT.md).


`starter-discovery-nacos` adapts Nacos as a service registry: each configured
Nacos server becomes ONE backend bean that serves both halves of the naming
idiom — the write side (registering the **current instance** into Nacos) and
the read side (a `cloud/discovery` backend for resolving other instances). It
is the Go-Spring equivalent of Spring Cloud Alibaba's `nacos-discovery`, and
the registry counterpart to [starter-config-nacos](../starter-config-nacos)'s
config role (the two are separate starters with separate config prefixes).

Use it for **VM / bare-metal / hybrid** deployments where the platform does not
register instances for you. In **pure Kubernetes** you would not use this
starter at all: the platform already registers every Pod behind a Service, so
you discover peers with [starter-discovery-k8s](../starter-discovery-k8s) — the family's
discovery-only backend — and
register nothing.

This starter publishes a **plain instance** (any transport — HTTP, gRPC, ...) to
Nacos. RPC-framework provider registration stays framework-native and is out of
scope (see [starter/DESIGN §3](../DESIGN.md)).

## Named Entries, One Bean Per Center

Configuration is a **capability table with named entries**: one
`spring.discovery.<name>.*` entry per Nacos server, each carrying
`backend=nacos` (the same shape as `spring.lock` / `spring.gorm`). There is no
default or unnamed entry — the name is part of the address. Each entry becomes
ONE backend bean named `<name>` implementing BOTH `registration.Registry` (write) and `discovery.Discovery`
(read), sharing the entry's client and namespace/group/cluster:

```properties
spring.discovery.main.backend=nacos
spring.discovery.main.server=10.0.0.1:8848
spring.discovery.dr.backend=nacos
spring.discovery.dr.server=10.0.2.1:8848   # a second center, bean dr
```

Two entries = one registration fanned out to two Nacos servers (Dubbo-style
default multi-write); entries across backends (nacos + zookeeper, ...) mix
freely in one app, and a bean name can never collide across backends — one
name is one entry.

## Registration Is Owned by starter-discovery

Importing this starter imports the registration core
([cloud/discovery](../../cloud/discovery)) transitively: a single `discoveryServer`
`gs.Server` collects ALL registry beans — across ALL backends — and registers
the instance into EVERY configured center once the app is ready, deregisters
from all of them as shutdown begins (via `PreStop`), and broadcasts
`UpdateWeight`. Any registration failure shuts the application down with an
error, so the centers can never split consumers' views.

Registration intent is `spring.registration.service-name` (plus
`spring.registration.addr`), shared by all centers. A pure consumer app configures
connection entries only and registers nothing.

## Installation

```bash
go get go-spring.org/starter-discovery-nacos
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-discovery-nacos"
```

### 2. Configure the Nacos server and the instance

```properties
# One Nacos server = one named entry (backend selects nacos; server is required).
spring.discovery.main.backend=nacos
spring.discovery.main.server=127.0.0.1:8848
spring.discovery.main.group=DEFAULT_GROUP
spring.discovery.main.cluster=DEFAULT

# The instance to advertise (backend-agnostic, shared by every center).
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1
```

That is all: on startup the instance is registered as an **ephemeral** Nacos
instance in every configured entry; the SDK keeps it registered over its gRPC
connection and Nacos drops it when the connection goes away; on shutdown it is
deregistered everywhere.

## Discovery

Consumers cite the **bean name** of an entry — no discovery-specific keys exist.
The bean is lazy on the read side: an app that never cites it never pays for
the discovery half.

```properties
spring.discovery.main.backend=nacos
spring.discovery.main.server=127.0.0.1:8848
spring.http-client.instances.users.discovery=main
```

Read and write share the entry's namespace/group/cluster, so they can never
diverge.

## Configuration

Connection, bound per entry under `spring.discovery.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `backend` | (required) | Implementation to use; must be `nacos` for this starter. An entry without `backend` fails startup with "backend is required"; an entry naming another backend is never validated against this table. |
| `server` | (required) | Nacos address: one `host:port`, or a comma-separated cluster list; missing fails at binding. |
| `namespace` | (empty) | Namespace id to register into; empty uses `public`. |
| `group` | `DEFAULT_GROUP` | Service group; clients must resolve within the same group. |
| `cluster` | `DEFAULT` | Nacos cluster name the instance belongs to. |
| `username` | (empty) | Auth username; empty for anonymous clusters. |
| `password` | (empty) | Auth password. |
| `timeout` | `5s` | Per-call timeout, including the startup probe (when `ping=true`). The SDK speaks milliseconds; the key stays a duration like every other timeout. |
| `tls.enabled` | `false` | Turn on the shared TLS block (TLS-enabled Nacos server). |
| `tls.ca-file` | (empty) | CA bundle for the server (private CA). |
| `tls.cert-file` / `tls.key-file` | (empty) | Client certificate / key for mTLS. |
| `tls.insecure-skip-verify` | `false` | Skip server certificate verification (testing only). |
| `scheme` | (empty, SDK default `http`) | Server scheme; set for HTTPS or a uniform scheme. |
| `context-path` | (empty, SDK default `/nacos`) | Server context path; set behind a gateway/reverse proxy. |
| `grpc-port` | `0` (SDK default: server port + 1000) | Server gRPC port; set when the port map differs. |
| `log-dir` | (empty, SDK default `./log` under the working directory) | SDK log directory. |
| `cache-dir` | (empty, SDK default `./cache` under the working directory) | SDK snapshot cache directory. |
| `log-level` | (empty, `info`) | `debug` / `info` / `warn` / `error`. |
| `enabled` | `true` | Turn the entry off without deleting it; a disabled entry contributes no beans. |
| `ping` | `false` | Probe the server once at construction and fail startup if unreachable (off by default: a center that is not up yet must not block startup). |
| `health` | `true` | Contribute a `health.Indicator` bean named `discovery-nacos:<name>` for this entry (actuator readiness/startup probes). |

Instance, bound under its own table `spring.registration` (backend-agnostic —
switching discovery backends is a blank-import swap plus the `backend` value,
not a config migration):

| Key | Default | Description |
| --- | --- | --- |
| `service-name` | (empty) | Logical name to publish; setting it is the registration intent (it also activates the `discoveryServer` bean). |
| `addr` | (required when registering) | Connectable `host:port` advertised to clients. Nacos identifies instances by ip:port, so no id key applies. |
| `weight` | `100` | Load-balancing weight; a negative value is normalized to `1` at write time, `0` drains. |
| `metadata.*` | (none) | Arbitrary key/value attributes stored with the instance. |

## How It Works

- Each entry's backend bean is constructed eagerly: it builds the naming
  client and, when `ping=true`, probes the server (a service listing), so a
  misconfigured or unreachable Nacos fails startup once per entry.
- The `discoveryServer` from the cloud/governance/controlplane/registration core collects every backend's
  registry, waits for readiness, then `Register`s the instance as
  **ephemeral** into each center. The instance stays alive through the SDK's
  gRPC connection; if the process dies without deregistering, Nacos drops it
  when the connection goes away.
- On shutdown `PreStop` deregisters from every center before the pre-stop
  delay, so discovery removes the instance while in-flight requests keep being
  served. `Stop` deregisters again as an idempotent fallback.

## Governance and observability boundary

Register, discover and the `ping` probe are all control-plane calls to the
registry itself, not data-plane calls to a business service, so they **bypass the
governance chain** (retry / rate-limit / breaker / fault injection) — the probe
is a direct call too, consistent with the framework's "probes are exempt by
construction" rule.

Observability lives **in this layer**, not in the shared `starter-nacos`
adapter: the read side's `discovery.Observer` watches each resolution sync, and
the write side's `registration.Observer` watches register / update-weight /
deregister, with spans and metrics labelled `discovery.system`,
`discovery.service`, and so on. The shared adapter supplies only the ctx-explicit
method set — the seam a future interceptor would use — and emits nothing.

Connection settings (`timeout`, ...) are **startup-time static config**; a
change requires a restart. At runtime only `UpdateWeight` and edits made
directly in the registry vary.

## Smoke Test

[examples/basic/check.sh](examples/basic/check.sh) runs the unit tests, then — if Docker is
available — starts a Nacos standalone server, boots [examples/basic/](examples/basic/main.go)
(which registers, reads the naming service back, then SIGTERMs itself so the
deregister path runs), and asserts the instance appeared. It is skipped
gracefully without Docker.

### Runtime weight adjustment

`Server.UpdateWeight(ctx, weight)` (on the `discoveryServer` bean) re-advertises
this instance with a new weight in EVERY center without deregistering:
consumers (loadbalance pools) pick the new value up on their next discovery
snapshot. A weight of 0 drains the instance (no traffic, still registered),
which is the standard zero-downtime rotation step before shutdown. Operators
can also edit the registered weight directly at a registry; the effect is
identical there.

### Log tag

Runtime logs from this module carry the tag `_app_discovery_nacos` (nacos discovery). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.discovery_nacos.type=Logger
logger.discovery_nacos.level=WARN
logger.discovery_nacos.tag=_app_discovery_nacos
```
