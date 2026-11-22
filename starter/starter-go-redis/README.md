# starter-go-redis

[English](README.md) | [中文](README_CN.md)

`starter-go-redis` provides a Redis client wrapper based on go-redis for
Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-go-redis
```

## Quick Start

### 1. Import the `starter-go-redis` Package

```go
import _ "go-spring.org/starter-go-redis"
```

### 2. Configure the Redis Instance

Add Redis configuration in your project's [configuration file](example/conf/app.properties):

```properties
spring.go-redis.instances.main.addr=127.0.0.1:6379
```

### 3. Inject the Redis Instance

```go
import StarterGoRedis "go-spring.org/starter-go-redis"

type Service struct {
    Redis *StarterGoRedis.Client `autowire:"main"` // wraps redis.UniversalClient
}
```

### 4. Use the Redis Instance

```go
str, err := s.Redis.Get(r.Context(), "key").Result()
str, err := s.Redis.Set(r.Context(), "key", "value", 0).Result()
```

## Topology

This starter's first phase supports the SINGLE-node topology only: every
entry dials `addr` (or resolves `service-name` through service discovery)
and registers the family's `*redis.Client`. Sentinel and cluster topologies
are out of scope for now.

## Compatibility

Dragonfly and Kvrocks speak the Redis wire protocol, so this starter drives
them unchanged — point `addr` at the Dragonfly/Kvrocks endpoint. RESP-only
features are shared; features outside the protocol (Dragonfly's
multi-tenancy, Kvrocks' namespace) are out of scope and need a custom driver.

## Core Features

The [main.go](example/main.go) program demonstrates and asserts three core Redis operations:

* **String SET/GET** — write a value with `Set(...)` and read it back with `Get(...)`.
* **INCR counter** — reset a key with `Del(...)` and then atomically increment it via `Incr(...)`.
* **EXPIRE + TTL** — attach an expiration with `Expire(...)` and inspect the remaining lifetime via `TTL(...)`.

## Advanced Features

* **Supports multiple Redis instances**: you can define multiple Redis instances in the configuration file and reference them by name.
* **Single topology**: every entry dials one node (or resolves it via service discovery)
  above. Every topology registers the same wrapper bean, `*StarterGoRedis.Client`; the raw client it embeds is a
* **Support Redis extensions**: implement the `Driver` interface to extend Redis functionality. `CreateClient`
  When several Driver
  beans coexist, an entry selects one by name:
  `spring.go-redis.instances.<name>.driver = <bean-name>` (empty = fall back to the family-wide `spring.<family>.default.driver`, then to the single Driver bean by type; naming a missing
  bean fails startup).
* **Startup connection validation (opt-in)**: set `ping=true` and after building the client the starter runs
  `HealthCheck` (a `Ping`), so a misconfigured address or unreachable server fails the boot instead of the first
  request. Off by default: a backend that is not up yet must not block startup.
* **Health check / readiness**: `HealthCheck(ctx, client)` is the readiness probe — the autowired `health.Indicator`
  delegates to it, and you can call it straight off the autowired client.
* **Connection-pool monitoring**: `client.PoolStats()` returns live pool counters (hits, misses, total/idle conns) for
  runtime monitoring.
* **TLS**: enable `tls.enabled` and provide `ca-file` (and `cert-file`/`key-file` for mutual TLS) to dial Redis over TLS;
  see the commented block in [app.properties](example/conf/app.properties).
* **Distributed cache backend**: `AsCache(client, codec)` adapts the client to `cloud/cache.Cache`, the shared (far)
  level of a multi-level cache. Values are serialized with the codec (nil defaults to JSON).
* **Distributed rate-limit counters**: `NewClusterLimiter(client)` returns a `ratelimit.Limiter` backed by an atomic
  Lua token bucket. Contribute it as a bean and every executor the driver builds spends it, so one budget per scope
  is shared across replicas — with none contributed each executor keeps a private budget of its own.
