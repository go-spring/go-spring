# starter-ants

[English](README.md) | [中文](README_CN.md)

`starter-ants` provides an in-process goroutine-pool wrapper based on
[ants](https://github.com/panjf2000/ants) for Go-Spring applications.

For a full configuration reference, assembly timing, and troubleshooting guide,
see [USAGE.md](USAGE.md).

## Installation

```bash
go get go-spring.org/starter-ants
```

## Quick Start

### 1. Import the `starter-ants` Package

```go
import _ "go-spring.org/starter-ants"
```

### 2. Configure the ants Pool

Add ants configuration in your project's [configuration file](example/conf/app.properties):

```properties
spring.ants.main.size=256
```

### 3. Inject the ants Pool

```go
import StarterAnts "go-spring.org/starter-ants"

type Service struct {
    Pool StarterAnts.Pool `autowire:"main"`
}
```

### 4. Use the ants Pool

```go
err := s.Pool.Submit(func() {
    // do work on a pooled goroutine
})
```

## Core Features

The [main.go](example/main.go) program demonstrates and asserts the core operations:

* **Submit** — dispatch tasks onto pooled goroutines and confirm they all run.
* **Instance isolation** — two named pools are fully independent, proven by their
  distinct capacities coming from configuration.
* **Nonblocking overload** — a full pool configured as nonblocking returns
  `ants.ErrPoolOverload` from `Submit` instead of blocking.
* **Panic handling** — a panicking task is caught by the pool and reported through
  the shared `goutil.ReportPanic` chain without crashing the worker.
* **Task observers** — register beans exported as `PoolObserver` to wrap every
  submitted task (e.g. context propagation, duration logging, per-pool rate limiting).

## Advanced Features

* **Multiple named pools**: the `spring.ants` prefix names the implementation,
  so every entry under `spring.ants.<name>` becomes a named `StarterAnts.Pool`
  bean; there is no `backend` discriminator.
* **Pluggable `Driver` bean**: override pool construction by providing a
  `StarterAnts.Driver` bean (selected by type, or by bean name via
  `spring.ants.<name>.driver`).
* **Built-in OTel metrics (`Observer`)**: automatically exports
  `ants.submit.total{instance,status}` and per-pool gauges
  (`ants.pool.cap`, `ants.pool.running`, `ants.pool.free`, `ants.pool.waiting`)
  through `NewOTelObserver()` (`gs.OnMissingBean[Observer]()`), replaceable by
  providing a custom `Observer` bean.
* **Graceful shutdown**: the destroy hook unregisters metrics gauges and calls
  `Release()` — or `ReleaseTimeout(d)` when `release-timeout` is configured —
  reclaiming workers cleanly on shutdown.
