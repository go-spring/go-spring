# starter-config-nacos

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against Nacos 2.4.3 and 3.2.2, and Polaris via the Nacos-compatible protocol, by the real-backend smoke suite. See the [control-plane support matrix](../SUPPORT.md).


`starter-config-nacos` integrates [Nacos](https://nacos.io/) as a **remote
configuration center** for Go-Spring, built on
github.com/nacos-group/nacos-sdk-go/v2. Blank-importing it registers a `nacos`
config provider that pulls application configuration from a Nacos config server
at startup and hot-reloads it at runtime without restarting.

This starter covers the config-center role only. Service discovery (Nacos
naming) is a separate concern and is not provided here.

## Installation

```bash
go get go-spring.org/starter-config-nacos
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-config-nacos"
```

### 2. Import config from Nacos

Declare the import in your configuration file using the provider syntax
`[optional:]nacos:<host>:<port>[,<host>:<port>...]/<dataId>?<query>`:

```properties
spring.config.import=optional:nacos:127.0.0.1:8848/gs-config-demo?group=DEFAULT_GROUP&format=properties
```

The full shared `Settings` block (cluster `server` list, `tls.*`, `scheme`,
`context-path`, `grpc-port`, SDK log/cache dirs, ...) binds flat from the fixed
`spring.config.nacos.*` properties; when that block is present the import URL
carries only the dataId:

```properties
spring.config.nacos.server=10.0.0.1:8848,10.0.0.2:8848
spring.config.nacos.tls.enabled=true
spring.config.nacos.tls.ca-file=/etc/certs/ca.pem
spring.config.import=optional:nacos:gs-config-demo?group=DEFAULT_GROUP
```

Explicit query values (e.g. `namespace`) still override the bound field for that
import. There is one connection block per backend kind.

Query parameters:

| Key          | Default         | Description                              |
|--------------|-----------------|------------------------------------------|
| `group`      | `DEFAULT_GROUP` | Nacos config group                       |
| `namespace`  | (public)        | Namespace id                             |
| `format`     | data id ext, else `properties` | Content format: `properties`/`yaml`/`toml`/`json` |
| `username`   | (empty)         | Auth username                            |
| `password`   | (empty)         | Auth password                            |
| `timeoutMs` | `5000`          | Per-call timeout in milliseconds         |
| `retryMs`   | `2000`          | Retry interval for installing the change listener (ms); also paces the alarm |

The host part also takes a comma-separated cluster list (e.g.
`nacos:10.0.0.1:8848,10.0.0.2:8848/app.yaml`) — the same shorthand the `server`
property key accepts.

Prefix with `optional:` so the application still starts when the data id does
not exist yet; the value is filled in once it is published.

### 3. Bind a dynamic field

Bind imported keys to a `gs.Dync[T]` field so they update live:

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

When the remote config changes, the provider's change listener triggers an
application property refresh, and all bound `gs.Dync` fields are updated
atomically. See [examples/basic/](examples/basic/main.go) for the full
publish to hot-reload flow.

## How It Works

- On startup, `spring.config.import` invokes the `nacos` provider, which builds a
  config client from the source string, fetches the data id, and registers a
  change listener.
- A remote change fires the listener, whose callback calls the framework's
  process-level `gs.RefreshProperties(ctx)` facade. That reloads all configuration
  sources (re-running this provider) and re-binds every `gs.Dync` field via a
  two-phase, atomic commit.

## Design Notes

**Bootstrap infrastructure, not a bean.** The provider runs during property
refresh, before any bean exists, so it builds its own Nacos SDK client from the
import string instead of receiving one through injection. Clients are cached per
connection tuple so repeated refreshes do not leak clients and their background
gRPC connections, and a remote change reaches the container through the
process-level `gs.RefreshProperties(ctx)` facade rather than bean wiring.

**Config-only role — intentional.** Nacos config and Nacos naming live at
different layers, so this starter covers the config center only — mirroring
Spring Cloud Alibaba's `nacos-config` / `nacos-discovery` split.

### Governance and observability boundary

This starter's Nacos client is **bootstrap infrastructure**: it exists before the
container does, so it deliberately opts out of the governance chain (retry /
rate-limit / breaker / fault injection), and the shared `starter-nacos` adapter
carries no instrumentation.

- **Governance does not apply.** These calls target the config center itself,
  not a business service, so there is no Service identity or matching
  vocabulary to hook into; the SDK already handles timeouts and listener
  reconnection.
- **Observability is log-only here.** Runtime logs carry the tag
  `_app_config_nacos`. A consumer that needs an instrumented client builds its
  own — [starter-governance-nacos](../starter-governance-nacos) does exactly
  that; don't add an interceptor in this layer.
- **Connection settings are static.** `timeoutMs` and `retryMs` are fixed at
  startup from the import source string; only the dataId's content changes at
  runtime (it triggers a property refresh), not the connection behavior.
  `retryMs` paces re-installing the listener and throttles its alarm; it does
  not change the per-call timeout.

### Log tag

Runtime logs from this module carry the tag `_app_config_nacos` (nacos config source). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.config_nacos.type=Logger
logger.config_nacos.level=WARN
logger.config_nacos.tag=_app_config_nacos
```

Full reference (per-key semantics, assembly timing, fault drills): [USAGE.md](USAGE.md).
