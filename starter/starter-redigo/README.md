# starter-redigo

[English](README.md) | [中文](README_CN.md)

`starter-redigo` provides a Redis client for Go-Spring based on
[redigo](https://github.com/gomodule/redigo). Every `spring.redis.<name>` entry declaring
`backend=redigo` registers a `*gredis.Client` bean (the `go-spring.org/cloud/redis` family
client) named after the entry, plus a `cache.Cache` bean named `redigo:<name>` and —
unless `health` is `false` (the default is `true`) — a `health.Indicator` bean named
`redigo:<name>`.

## Installation

```bash
go get go-spring.org/starter-redigo
```

## Quick Start

### 1. Import the `starter-redigo` Package

```go
import _ "go-spring.org/starter-redigo"
```

### 2. Configure the Redis Instance

Add Redis configuration in your project's [configuration file](examples/basic/conf/app.properties):

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379
```

### 3. Inject the Redis Instance

```go
import gredis "go-spring.org/cloud/redis"

type Service struct {
    Redis *gredis.Client `autowire:"cache"`
}
```

### 4. Use the Redis Instance

```go
_, err := s.Redis.Set(ctx, "key", "value").Result()
v, err := s.Redis.Get(ctx, "key").Result()
```

## Core Features

The [main.go](examples/basic/main.go) file demonstrates the following core Redis features:

* **String SET/GET**: store a string value with `SET` and retrieve it with `GET`.
* **INCR counter**: atomically increment an integer counter with `INCR`.
* **EXPIRE + TTL**: attach a time-to-live to a key with `EXPIRE` and inspect it with `TTL`.
* **Chunked pipeline**: with `max-batch-size=2`, five SETs go out as 2+2+1 writes while the
  caller still sees one call.

## Advanced Features

* **Supports multiple Redis instances**: you can define multiple Redis instances in the configuration file and reference them by name.
* **Support Redis extensions**: implement the `Driver` interface to extend Redis assembly — see the
  `examples/driver/driver.go` implementation `AnotherRedisDriver`.
* **Startup connectivity probe (opt-in)**: with `ping=true`, after the pool is created the constructor calls
  `Client.Probe` (one connection, one `PING`); `Probe` carries its own 1-second budget and bypasses the
  governed executor, so a tight limiter or an open breaker cannot turn a healthy client into a failed
  startup probe. Default is `false`: redigo pools are lazy, so a misconfigured address surfaces on the
  first command.
* **Service discovery**: set `service-name` (and `discovery` to name the registered discovery backend;
  there is no family-wide default) instead of `addr`; `outbound.Runtime.DiscoveryChain` resolves the service
  and registers the governed `loadbalance` chain under the instance label. Commands pick an endpoint **per
  round** — a retry re-picks and excludes the peers this call already failed against. Combined with
  `pool.max-lifetime`, pooled connections recycle onto updated addresses without rebuilding the pool. On
  shutdown the chain is released; freshness lives in the discovery backend, and there is no per-pool
  background watch. See [discovery.go](examples/discovery/discovery.go) for a backend example.
* **Health check / readiness**: `health` defaults to `true` and registers a `health.Indicator` named
  `redigo:<name>` whose probe is `Client.Probe` (one PING, one-second budget, bypasses the governed
  executor). Set `health=false` to register no indicator.
* **Connection-pool monitoring**: `Client.Stats()` returns `connpool.PoolStats` (Active/Idle/Endpoints,
  the connection ceilings, and cumulative Hit/Dialed/Exhausted/DialFailed).
* **TLS**: enable `tls.enabled` and provide `tls.ca-file` (and `tls.cert-file`/`tls.key-file` for mutual TLS)
  to dial Redis over TLS; `tls.server-name` and `tls.insecure-skip-verify` follow the shared `tls` block
  semantics.

## Observability

redigo ships no official OpenTelemetry instrumentation. The command's semantic identity is declared in the
family client `cloud/redis`: the span name and the `db.system`/`db.operation` labels, plus the command
summary as `db.statement` span/log detail (command + first argument, truncated to 512 bytes). The signals
themselves are emitted by the resilience layer — the one point on the command chain that sees a whole call,
retries included — so beside the call-level `db.client.operation.duration` histogram every call also reports
an attempt-level `db.client.attempt.duration` one, and an access log tagged `_app_redis_access`. Pool
counters report through the shared `connpool.*` metrics labelled `pool="redigo:<service-name or addr>"`.
All of it is a no-op unless `starter-otel` installs providers.

> This starter is the only Redis driver in this repository. Earlier releases also shipped `starter-go-redis`; it was removed because its single-address pool model cannot express the framework's per-round addressing and centralized pool control, and since go-redis v9.17 its dial path replaces the caller's context. See [GUIDE](GUIDE.md#为什么只保留-redigo-driver) for the full rationale.
