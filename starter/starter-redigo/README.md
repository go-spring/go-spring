# starter-redigo

[English](README.md) | [中文](README_CN.md)

`starter-redigo` provides a Redis client wrapper based on redigo for
Go-Spring applications.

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

Add Redis configuration in your project's [configuration file](examples/load/wiring_test.go/conf/app.properties):

```properties
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
```

### 3. Inject the Redis Instance

```go
import StarterRedigo "go-spring.org/starter-redigo"

type Service struct {
    Redis *StarterRedigo.Pool `autowire:"main"`
}
```

### 4. Use the Redis Instance

```go
c := s.Redis.Get() // borrow a pooled connection
defer c.Close()
str, err := redis.String(c.Do("GET", "key"))
_, err = c.Do("SET", "key", "value")
```

## Core Features

The [main.go](examples/load/wiring_test.go/main.go) file demonstrates the following core Redis features:

* **String SET/GET**: store a string value with `SET` and retrieve it with `GET`.
* **INCR counter**: atomically increment an integer counter with `INCR`.
* **EXPIRE + TTL**: attach a time-to-live to a key with `EXPIRE` and inspect it with `TTL`.

## Advanced Features

* **Supports multiple Redis instances**: you can define multiple Redis instances in the configuration file and reference them by name.
* **Support Redis extensions**: implement the `Driver` interface to extend Redis functionality — see the
  examples/load/wiring_test.go implementation `AnotherRedisDriver`.
* **Startup connection validation (opt-in)**: set `ping=true` to run one `PING` (through a
  bare connection and `PING`) at boot; with the default `false`, a misconfigured address surfaces on the first command
  (redigo pools are lazy).
* **Service discovery**: set `service-name` (and `discovery` to name the registered backend; there is no default backend)
  instead of `addr`; a `Resolver` resolves the service through the registered `discovery.Discovery` backend and dials a
  live endpoint for every new pool connection. Combined with `conn-max-lifetime`, pooled connections recycle onto updated
  addresses without rebuilding the pool. On shutdown the starter stops the background watch. See
  [discovery.go](examples/load/wiring_test.go/discovery.go) for a backend examples/load/wiring_test.go.
* **Health check / readiness**: the autowired client PINGs through its full chain — the
  `health.Indicator` delegates to it.
* **Connection-pool monitoring**: `pool.Stats()` returns live pool counters (active/idle connections) for runtime
  monitoring.
* **TLS**: enable `tls.enabled` and provide `ca-file` (and `cert-file`/`key-file` for mutual TLS) to dial Redis over TLS.
  The TLS field layout mirrors the family contract.

## Observability

redigo ships no official OpenTelemetry instrumentation. The starter therefore declares what each command is (`observe.go`): the span name, the
`db.system`/`db.operation` labels, and the command summary as `db.statement` span/log detail. The signals themselves
are emitted by the resilience layer — the one point on the command chain that sees a whole call, retries included — so
beside the call-level `db.client.operation.duration` histogram every call also reports an attempt-level
`db.client.attempt.duration` one, and an access log tagged `_app_redigo_access`. All of it is a no-op unless
`starter-otel` installs providers.

> This starter is the only Redis driver in this repository. Earlier releases also shipped `starter-go-redis`; it was removed because its single-address pool model cannot express the framework's per-round addressing and centralized pool control, and since go-redis v9.17 its dial path replaces the caller's context. See [GUIDE §14](GUIDE.md#十四为什么只保留-redigo-driver) for the full rationale.
