# starter-config-consul

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against Consul 1.21.5 by the real-backend smoke suite. See the [control-plane support matrix](../SUPPORT.md).


`starter-config-consul` integrates
[Consul KV](https://developer.hashicorp.com/consul/docs/dynamic-app-config/kv) as
a **remote configuration center** for Go-Spring, built on
github.com/hashicorp/consul/api. Blank-importing it registers a `consul` config
provider that pulls application configuration from a Consul agent at startup and
hot-reloads it at runtime without restarting.

This starter covers the config-center role only. Service discovery through the
Consul catalog is a separate concern and is not provided here.

## Installation

```bash
go get go-spring.org/starter-config-consul
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-config-consul"
```

### 2. Import config from Consul

Declare the import in your configuration file using the provider syntax
`[optional:]consul:<host>:<port>/<kv-path>?<query>`:

```properties
spring.config.import=optional:consul:127.0.0.1:8500/gs-config-demo?format=properties
```

The full shared `Settings` block (address, `tls.*`, `namespace`,
`ping`/`ping-timeout`, ...) binds flat from the fixed `spring.config.consul.*`
properties; when that block is present the import URL carries only the KV path:

```properties
spring.config.consul.address=10.0.0.1:8500
spring.config.consul.tls.enabled=true
spring.config.consul.tls.ca-file=/etc/certs/ca.pem
spring.config.import=optional:consul:gs-config-demo?format=properties
```

Explicit query values (e.g. `datacenter`) still override the bound field for that
import. There is one connection block per backend kind.

Query parameters:

| Key          | Default                        | Description                                           |
|--------------|--------------------------------|-------------------------------------------------------|
| `format`     | KV path ext, else `properties` | Content format: `properties`/`yaml`/`toml`/`json`     |
| `scheme`     | `http`                         | `http` or `https`                                     |
| `token`      | (empty)                        | ACL token; empty means anonymous                      |
| `datacenter` | (agent default)                | Datacenter override                                   |

Prefix with `optional:` so the application still starts when the KV path does
not exist yet; the value is filled in once it is published.

### 3. Bind a dynamic field

Bind imported keys to a `gs.Dync[T]` field so they update live:

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

When the KV value changes, the provider's blocking-query watcher triggers an
application property refresh, and all bound `gs.Dync` fields are updated
atomically. See [examples/basic/](examples/basic/main.go) for the full
publish to hot-reload flow.

## How It Works

- On startup, `spring.config.import` invokes the `consul` provider, which builds a
  Consul API client from the source string, reads the KV path, and starts a
  blocking-query watcher against it.
- A KV change bumps the query's `LastIndex`; the watch goroutine's callback calls
  the framework's process-level `gs.RefreshProperties(ctx)` facade. That reloads all
  configuration sources (re-running this provider) and re-binds every `gs.Dync`
  field via a two-phase, atomic commit.
- The provider's `Close` cancels the watch generation, waits for its watchers and
  drops the cached clients; a later `Load` rebuilds them from scratch.

## Design Notes

**The watcher starts from the index the first read observed.** `Load` reads the
KV path, then registers the watch seeded with that read's `LastIndex` (zero when
absent or unknown). The watch resumes from there, so a change landing between
the read and watch start is reported instead of folded into the baseline;
registering regardless of the read outcome keeps a missing `optional:` key
watched as well.

**Config and discovery stay in separate starters.** `config` and `discovery`
live at different layers (provider registration vs. bean wiring), so one
mega-starter covering both would blur the module graph. The split mirrors Spring
Cloud Alibaba's `nacos-config` / `nacos-discovery`.

**A hand-rolled blocking query, not the `consul/api/watch` library.** The
provider only needs "did the index change since last time", which a blocking
`KV().Get` loop expresses in ~30 lines and keeps the watcher structurally
identical to the etcd variant.

### Log tag

Runtime logs from this module carry the tag `_app_config_consul` (consul config source). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.config_consul.type=Logger
logger.config_consul.level=WARN
logger.config_consul.tag=_app_config_consul
```

Full reference (per-key semantics, assembly timing, fault drills): [USAGE.md](USAGE.md).
