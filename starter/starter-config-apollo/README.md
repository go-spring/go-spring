# starter-config-apollo

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 3** — Not verified against a real Apollo server yet; only the wiring and unit tests are covered. See the [control-plane support matrix](../SUPPORT.md).


`starter-config-apollo` integrates [Apollo](https://github.com/apolloconfig/apollo)
as a **remote configuration center** for Go-Spring, built on
github.com/apolloconfig/agollo/v4. Blank-importing it registers an `apollo`
config provider consumed via `spring.config.import`; remote config changes are
hot-reloaded at runtime through agollo's change notifications, without a
restart.

This starter covers the config-center role only.

## Installation

```bash
go get go-spring.org/starter-config-apollo
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-config-apollo"
```

### 2. Import config from Apollo

Declare the import in your configuration file using the provider syntax
`[optional:]apollo:<host>:<port>/<namespace>?<query>`:

```properties
spring.config.import=optional:apollo:127.0.0.1:8080/application?appId=demo
```

Query parameters:

| Key       | Default                       | Description                                    |
|-----------|-------------------------------|------------------------------------------------|
| `appId`   | (required)                    | Apollo application id                          |
| `cluster` | `default`                     | Apollo cluster name                            |
| `secret`  | (empty)                       | Access key for namespaces that require one     |
| `format`  | namespace ext, else `properties` | Content format: `properties`/`yaml`/`yml`/`json` |

Prefix with `optional:` so the application still starts (with a warn skip) when
the server reports the namespace as missing or empty; a failed fetch (server
unreachable, auth failure, server error) still fails startup regardless of
`optional:`. The listener is installed before the first fetch, so a namespace
created and published after startup hot-reloads.

### 3. Bind a dynamic field

Bind imported keys to a `gs.Dync[T]` field so they update live:

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

When the remote namespace changes, the provider's change listener triggers an
application property refresh and every bound `gs.Dync` field is re-bound
atomically. See [examples/basic/](examples/basic/main.go) for the full publish to hot-reload
flow.

## How It Works

- One agollo client per `(server, appId, cluster, secret, namespace)` tuple —
  agollo fixes the namespace at client creation time.
- The change listener is installed **before** the first fetch, and the client is
  always created with `MustStart: false`, so a namespace that is empty or does
  not exist at startup also hot-reloads. When the content is empty the starter
  probes the server once to tell "the server has no such config" (which
  `optional:` may skip) from "the fetch failed" (always a startup error).
- Plain namespace names (`application`) are Apollo-native `properties`; a
  namespace with a `.yaml`/`.yml`/`.json` extension makes the Apollo server
  return that format, which the provider parses accordingly.
- Each listener carries the current watch generation: `Close` cancels that
  generation, closes the clients and drops both caches, so a callback from an
  old watch cannot write a refresh after a later `Load` has armed a new one.

## Design Notes

**agollo v4 instead of a hand-rolled HTTP client.** agollo is the official
Apollo Go SDK and already ships the `notifications/v2` long-polling loop, the
in-memory namespace cache, local-file backup and secret signing. Rebuilding
those on the standard library — or switching to the Apollo OpenAPI, which has
no push notification — would mean hand-rolling the notification loop for no
gain. The one concession: agollo fixes `NamespaceName` at client creation,
which is why the namespace is part of the client cache key.

**Delegate wire parsing to agollo.** agollo's initial sync fetches
`/configfiles/json/...` (a raw JSON object, not the ApolloConfig envelope);
the starter relies on agollo's own parsing there and only parses namespace
*content* itself via `spring/conf/reader`.

**A mock config service instead of a dockerized quick-start.** Apollo's
quick-start stack needs MySQL plus the configservice/admin/portal trio; since
the starter's contract is the provider seam, the examples/basic/'s mock — serving the
endpoints agollo drives, including the `notifications/v2` long poll — exercises
cold load *and* hot reload end to end without the stack (and without a docker
dependency in CI).

### Log tag

Runtime logs from this module carry the tag `_app_config_apollo` (apollo config source). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.config_apollo.type=Logger
logger.config_apollo.level=WARN
logger.config_apollo.tag=_app_config_apollo
```

Full reference (per-key semantics, assembly timing, fault drills): [USAGE.md](USAGE.md).
