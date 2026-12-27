# starter-governance-etcd

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against etcd 3.5 by the real-backend smoke suite. See the [control-plane support matrix](../SUPPORT.md).


`starter-governance-etcd` is the etcd member of the governance rule-source
family. A deployment has ONE transport — one etcd client, one `backend` — but
each control-plane root addresses its own document. Every configured root gets
its own `source.Source` instance watching its own etcd key, and each changed
version is pushed into that root's center through the two-method
`source.Source` contract of
[`cloud/governance/capability/source`](../../cloud/governance/capability/source).

The roots and their document types are fixed vocabulary:

| Root | Document type |
|------|---------------|
| `loadbalance` | `loadbalance.Settings` |
| `timeoutretry` | `resilience.TimeoutRetrySettings` |
| `ratelimit` | `resilience.RateLimitSettings` |
| `circuitbreaker` | `resilience.BreakerSettings` |
| `admission` | `admission.Settings` |
| `fault` | `fault.Document` |

Blank-importing this module is inert until `spring.governance.source` is
configured; then it registers one `source.Source[T]` bean per root named in the
`key` table. A changed document refreshes that root only — the application's own
properties are never re-bound.

## Why a separate module from starter-config-etcd

Both starters speak etcd, but they play different roles and must not be merged:

* The governance document is **governance's own**, not an application-config
  import. Enabling governance must never turn on app-wide property refresh, and
  enabling remote configuration must never arm governance.
* [`starter-config-etcd`](../starter-config-etcd/README.md) owns the
  `spring.config.import` remote-configuration role: a change there re-reads and
  re-binds the whole application. This module owns the rule-source role: a
  change on one key refreshes its root **only**.
* Splitting them also lets the source own its client exclusively, free to carry
  its own instrumentation independently of the config-import bootstrap client.

## Installation

```bash
go get go-spring.org/starter-governance-etcd
```

## Quick Start

### 1. Import the starter

```go
import _ "go-spring.org/starter-governance-etcd"
```

The starter links every control-plane root; once configured it registers a
`source.Source[T]` per root named under `spring.governance.source.key`, which
arms that root's center.

### 2. Configure the source

Add the bootstrap keys to your configuration file:

```properties
spring.governance.source.backend=etcd
spring.governance.source.endpoints=127.0.0.1:2379
spring.governance.source.app-name=order
```

`backend` and `endpoints` are required; auth, timeouts, TLS and format fall
back to their defaults (see [Configuration Keys](#configuration-keys)).

Each root's document location defaults to
`/<app-name>/governance/<root>.yaml`; an explicit
`spring.governance.source.key.<root>` overrides it. A root whose derived key
has no document stays unconfigured instead of failing startup, while an
explicitly configured key that is missing fails fast.

### 3. Publish each root's document to its key

The `loadbalance` key holds a `loadbalance.Settings` document. The root
`balancer` is the default every service runs under; `services` holds
per-service overrides (`service` is matched exactly against the label a client
registers):

```yaml
balancer: round_robin
request-failures: 5
services:
  - service: redis:cache
    balancer: consistent_hash
    consistent-hash-replicas: 200
```

Documents carry no capability prefix: the address in the `key` table already
identifies the root, so the document's content is that root's own config.

`consistent_hash` and `zone-aware` read their routing input from the caller, not
from this document: the application binds `chain.WithOptions(ctx,
chain.Options{HashKey: k})` for affinity or `chain.Options{Zone: z}` for locality
before the call, and the load-balancing executor reads it on each round. A
starter never derives a key on the caller's behalf. Without a bound key
`consistent_hash` falls back to round-robin, and without a zone `zone-aware`
passes through to the underlying strategy.

### 4. Run

The initial `Get` seeds each snapshot at startup. An explicitly configured key
must exist — a missing or unparseable document fails startup; a key derived
from `app-name` may be absent and simply leaves that root unconfigured (the
watch still picks it up if it appears later). After that, every PUT on a key is
pushed into its center without a restart.

Observe the result through the actuator (when `starter-actuator` is linked):

```bash
curl :9370/governance
# {"roots":[{"root":"loadbalance","source":"etcd:/order/governance/loadbalance.yaml",
#            "applied":"42","seen":"42","state":"ready","at":"..."}]}
```

## Configuration Keys

The transport block lives under `spring.governance.source` (exact match):

| Key | Default | Description |
|-----|---------|-------------|
| `backend` | (required) | Must be `etcd`; another value makes this starter step aside |
| `endpoints` | (required) | etcd nodes, one address or a comma-separated list |
| `app-name` | `""` | Application identity used to derive a root's default key; required when any root has no explicit entry |
| `username` | `""` | etcd auth username; empty means no auth |
| `password` | `""` | etcd auth password |
| `dial-timeout` | `5s` | initial dial timeout |
| `tls.*` | off | optional transport TLS (starter-etcd's shared block) |
| `format` | key extension, else `properties` | document format override, shared by all roots |

The locator table lives under `spring.governance.source.key`:

| Key | Default | Description |
|-----|---------|-------------|
| `loadbalance` / `timeoutretry` / `ratelimit` / `circuitbreaker` / `admission` / `fault` | `/<app-name>/governance/<root>.yaml` | etcd key holding that root's document; an entry overrides the derived key |

## Further reading

[USAGE.md](USAGE.md) — the complete worked examples/basic/, the publish path, fault
drills and the per-key reference.
