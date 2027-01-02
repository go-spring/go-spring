# starter-discovery-consul

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against Consul 1.21.5 by the real-backend smoke suite. See the [control-plane support matrix](../SUPPORT.md).


`starter-discovery-consul` registers the **current instance** into a Consul
service registry — the provider-side counterpart to Go-Spring's client-side
discovery (`cloud/discovery`) — **and** provides the consumer-side Consul
discovery backend, so one starter serves both halves of the naming idiom. It is
the Go-Spring equivalent of Spring Cloud's `ServiceRegistry` + `DiscoveryClient`,
backed by Consul TTL health checks.

Use it for **VM / bare-metal / hybrid** deployments where the platform does not
register instances for you. In **pure Kubernetes** you would not use this
starter at all: the platform already registers every Pod behind a Service, so
you discover peers with [starter-discovery-k8s](../starter-discovery-k8s) — the family's
discovery-only backend — and
register nothing.

This starter publishes a **plain instance** (any transport — HTTP, gRPC, ...) to
Consul. RPC-framework provider registration stays framework-native and is out of
scope (see [starter/DESIGN §3](../DESIGN.md)).

## Model

Configuration is a **capability table with named entries**: each
`spring.discovery.<name>.*` entry whose `backend` is `consul` describes ONE
Consul agent/cluster and becomes ONE backend bean named `<name>` that implements BOTH the write
side (`registration.Registry`) and the read side (`discovery.Discovery`), sharing
the entry's client. There is no default/unnamed entry.

Registration itself is owned by the [cloud/discovery](../../cloud/discovery)
core (imported transitively): its single `discoveryServer` `gs.Server` collects
the registry beans of **every** configured center — across backends — and
registers the instance into all of them once the app is ready, deregisters from
all on shutdown, and broadcasts `UpdateWeight`. Configure two entries (consul +
consul, or consul + etcd, ...) plus `spring.registration.service-name` and you get
dual/multi registration with zero extra config.

The starter opens no port: the exported `gs.Server` exists purely so
registration plugs into the server lifecycle — the instance is published **once
the application is ready** and deregistered **as shutdown begins** (via
`PreStop`), so discovery stops handing it out before it actually stops serving.
That ordering is what makes a rolling restart lossless.

## Installation

```bash
go get go-spring.org/starter-discovery-consul
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-discovery-consul"
```

### 2. Configure the Consul agents and the instance

```properties
# One entry per Consul agent under spring.discovery; "main" is the entry name (your choice).
spring.discovery.main.backend=consul
spring.discovery.main.address=127.0.0.1:8500
spring.discovery.main.ttl=15s
spring.discovery.main.deregister-critical-after=1m

# A second entry = a second center = dual registration (zero extra config).
# spring.discovery.dr.backend=consul
# spring.discovery.dr.address=10.9.0.1:8500

# The instance to advertise (backend-agnostic, shared by every center).
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1
```

That is all: on startup the instance is registered into **every** configured
agent and kept alive by a TTL heartbeat; on shutdown it is deregistered
everywhere. Each entry's bean is also a discovery backend named `<name>`
(see below), so a client elsewhere — or this process itself — resolves it by
service name through the shared connection.

## Configuration

### Registering (this instance)

Connection, bound per entry under `spring.discovery.<name>`; the entry belongs to
this starter only when `backend` is `consul`:

| Key | Default | Description |
| --- | --- | --- |
| `backend` | (required) | Implementation to use for this entry; `consul` for this starter. An entry without `backend` fails startup with `backend is required`. |
| `address` | (required) | Consul HTTP API address; setting an entry activates it. |
| `scheme` | `http` | `http` or `https`. |
| `datacenter` | (empty) | Datacenter to register into; empty uses the agent's. |
| `token` | (empty) | ACL token. |
| `namespace` | (empty) | Consul Enterprise namespace. |
| `ping` | `false` | Startup probe: one catalog listing, fails boot when the agent is unreachable. |
| `ping-timeout` | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. |
| `tls.enabled` | `false` | Turn on the shared TLS block (with `scheme=https`). |
| `tls.ca-file` | (empty) | CA bundle for the Consul server (private CA). |
| `tls.cert-file` | (empty) | Client certificate for mTLS; requires `tls.key-file`. |
| `tls.key-file` | (empty) | Client private key for mTLS; requires `tls.cert-file`. |
| `tls.insecure-skip-verify` | `false` | Skip server certificate verification (testing only). |
| `ttl` | `15s` | TTL health check; the starter heartbeats at half this interval. |
| `deregister-critical-after` | `1m` | Consul drops the instance if its check stays critical this long (e.g. after a crash). |

Each entry with `backend=consul` becomes ONE backend bean `<name>` — one client,
one lifecycle (a startup probe only when `ping=true`); both halves of the naming
idiom share them, so read and write can never diverge. One name is one entry,
so bean names cannot collide across backends. **Registration activates only
when `spring.registration.service-name` is set**; a consumer-only app omits
that key and registers nothing.

Instance, bound under `spring.registration` (backend-agnostic, shared by every
center — switching discovery backends is a blank-import swap, not a config
migration):

| Key | Default | Description |
| --- | --- | --- |
| `service-name` | (required) | Logical name to publish; the same name clients resolve. |
| `addr` | (required) | Connectable `host:port` advertised to clients. |
| `id` | (empty) | Instance id override; empty derives a stable one from `service-name` + `addr`. |
| `weight` | `100` | Load-balancing weight stored with the instance. |
| `metadata.*` | (none) | Arbitrary key/value attributes stored with the instance. |

### Discovering (other instances)

Discovery needs **no configuration of its own**: each entry's bean IS a
`cloud/discovery` backend under the bean name `<name>`. Client starters
cite that name:

```properties
spring.discovery.main.backend=consul
spring.discovery.main.address=127.0.0.1:8500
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
spring.discovery.main.backend=consul
spring.discovery.main.address=127.0.0.1:8500
spring.http-client.instances.users.discovery=main
```

Multi-agent discovery is now just multiple entries: discover from `dr`
while registering into `main` and `dr` — or from an entry you
never register into at all.

Resolve asks Consul for **passing** instances only, so unhealthy instances
never enter the snapshot. Freshness is a background Consul blocking query
(index-based long poll) per resolved service: the first Resolve seeds a cache,
the blocking query keeps it current, later Resolves are in-memory reads. The
advertised passing weight becomes the endpoint weight; an optional `scheme`
meta key carries transport selection, mirroring the etcd/nacos adapters.

## How It Works

- The module is conditioned on `OnProperty("spring.discovery")` — it runs
  whenever the table exists — and binds `conf.BindByBackend[ConsulConfig](p,
  "${spring.discovery}", "consul")`, so only entries whose `backend` is `consul`
  are validated against this schema and produce beans. For each such entry the
  starter builds ONE backend bean (`<name>`) holding the agent's client and both
  halves of the naming idiom. With `ping=true` it probes the agent
  (`Catalog().Services`) so an unreachable one fails startup, once per entry.
- The `discoveryServer` from the [cloud/governance/controlplane/registration](../../cloud/governance/controlplane/registration) core
  (transitively imported) collects every backend's registry — across all
  backends — and waits for readiness, then `Register`s the instance into every
  center with a Consul **TTL health check**. It passes the check immediately
  and keeps it passing on a background heartbeat at half the TTL.
- On shutdown `PreStop` deregisters the instance from every center (stopping
  the heartbeats and removing them from Consul) before the pre-stop delay, so
  discovery removes it while in-flight requests keep being served. `Stop`
  deregisters again as an idempotent fallback.

## Smoke Test

[examples/basic/check.sh](examples/basic/check.sh) runs the unit tests, then — if Docker is
available — starts a Consul dev agent, boots [examples/basic/](examples/basic/main.go) (which
registers, resolves its own registration back through the derived discovery
backend, then SIGTERMs itself so the deregister path runs), and asserts the
instance appeared. It is skipped gracefully without Docker.


### Runtime weight adjustment

`Server.UpdateWeight(ctx, weight)` re-advertises this instance with a new
weight without deregistering: consumers (loadbalance pools) pick the new value
up on their next discovery snapshot — one Watch push cycle. A weight of 0
drains the instance (no traffic, still registered), which is the standard
zero-downtime rotation step before shutdown. Operators can also edit the
registered weight directly at the registry; the effect is identical.
### Log tag

Runtime logs from this module carry the tag `_app_discovery_consul` (consul discovery). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.discovery_consul.type=Logger
logger.discovery_consul.level=WARN
logger.discovery_consul.tag=_app_discovery_consul
```
