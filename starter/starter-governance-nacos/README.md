# starter-governance-nacos

[English](README.md) | [中文](README_CN.md)

`starter-governance-nacos` is the Nacos member of the governance rule-source
family. It watches ONE Nacos dataId holding an endpoint-selection document
(`loadbalance.Settings`) and pushes each changed version into the selection
center through the two-method `source.Source` contract of
[`cloud/governance/capability/source`](../../cloud/governance/capability/source).

Blank-importing this module is inert until `source.nacos.*` is configured; then
it registers one `source.Source[loadbalance.Settings]` bean. A changed document
refreshes endpoint selection only — the application's own properties are never
re-bound.

## Why a separate module from starter-config-nacos

Both starters speak Nacos, but they play different roles and must not be merged:

* The governance document is **governance's own**, not an application-config
  import. Enabling governance must never turn on app-wide property refresh, and
  enabling remote configuration must never arm governance.
* [`starter-config-nacos`](../starter-config-nacos/README.md) owns the
  `spring.config.import` remote-configuration role: a change there re-reads and
  re-binds the whole application. This module owns the selection-rule role: a
  change on its dataId refreshes the selection root **only**.
* Splitting them also lets the source own its client exclusively, free to carry
  its own instrumentation independently of the config-import bootstrap client.

## Installation

```bash
go get go-spring.org/starter-governance-nacos
```

## Quick Start

### 1. Import the starter

```go
import _ "go-spring.org/starter-governance-nacos"
```

The starter links the loadbalance control-plane root; once configured it
registers a `source.Source` bean, which arms the root's center.

### 2. Configure the source

Add the bootstrap keys to your configuration file:

```properties
source.nacos.server=127.0.0.1:8848
source.nacos.data-id=governance.yaml
```

`server` and `data-id` are required; group, namespace, auth, timeouts and format
fall back to their defaults (see [Configuration Keys](#configuration-keys)).

### 3. Publish the selection document to the dataId

The dataId holds a `loadbalance.Settings` document. The root `balancer` is the
default every service runs under; `services` holds per-service overrides
(`service` is matched exactly against the label a client registers):

```yaml
balancer: round_robin
request-failures: 5
services:
  - service: redis:cache
    balancer: consistent_hash
    consistent-hash-replicas: 200
```

An empty `balancer` falls back to round-robin. A document that binds no keys is
legal and configures nothing.

### 4. Run

The initial `GetConfig` seeds the snapshot at startup, so the dataId must exist
before the application boots; a missing or unparseable document fails startup.
After that, every publish is pushed into the center without a restart.

Observe the result through the actuator (when `starter-actuator` is linked):

```bash
curl :9370/governance
# {"roots":[{"root":"loadbalance","source":"nacos:DEFAULT_GROUP/governance.yaml",
#            "applied":"a1b2c3d4e5f6","seen":"a1b2c3d4e5f6","state":"ready","at":"..."}]}
```

## Configuration Keys

All keys live under `source.nacos` (exact match):

| Key | Default | Description |
|-----|---------|-------------|
| `server` | (required) | Nacos servers, one address or a comma-separated list |
| `data-id` | (required) | dataId holding the selection document |
| `group` | `DEFAULT_GROUP` | group locating the dataId |
| `namespace` | `""` | namespace id; empty uses `public` |
| `username` / `password` | `""` | Nacos auth; empty means anonymous |
| `timeout` | `5s` | per Nacos API call |
| `scheme` / `context-path` / `grpc-port` | SDK defaults | server-level options for gateways/reverse proxies |
| `format` | dataId extension, else `properties` | document format override |

## Further reading

[USAGE.md](USAGE.md) — the complete worked example, the publish path, fault
drills and the per-key reference.
