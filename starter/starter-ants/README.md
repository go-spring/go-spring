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

Add ants configuration in your project's [configuration file](examples/basic/conf/app.properties):

```properties
spring.ants.main.size=256
```

### 3. Inject the ants Pool

```go
import (
    _ "go-spring.org/starter-ants" // registers the pool beans
    "go-spring.org/cloud/gopool"
)

type Service struct {
    Pool *gopool.Pool `autowire:"main"`
}
```

### 4. Use the ants Pool

```go
// Submit mirrors goutil.Go: the task receives ctx and the returned
// handle replaces a caller-side WaitGroup.
h, err := s.Pool.Submit(ctx, func(ctx context.Context) {
    // do work on a pooled goroutine
}, goutil.DetachCancel)

// For a task that returns a value, use SubmitValue (the goutil.GoValue counterpart).
f, err := s.Pool.SubmitValue(ctx, func(ctx context.Context) (string, error) {
    return "done", nil
}, goutil.DetachCancel)
v, err := f.Wait()
```

## Core Features

The [main.go](examples/basic/main.go) program demonstrates and asserts the core operations:

* **Submit** — dispatch tasks onto pooled goroutines and join them through their handles.
* **Instance isolation** — two named pools are fully independent, proven by their
  distinct capacities coming from configuration.
* **Nonblocking overload** — a full pool configured as nonblocking returns
  `gopool.ErrPoolOverload` from `Submit` instead of blocking.
* **Handle-based Submit** — `Submit(ctx, f, mode) (*goutil.Status, error)` mirrors `goutil.Go`; the task gets `ctx`, the caller gets a completion handle, `SubmitValue` mirrors `goutil.GoValue`
* **Panic handling** — a panicking task is recovered by the same `goutil` machinery and reported through
  the shared `goutil.ReportPanic` chain without crashing the worker.

## Advanced Features

* **Multiple named pools**: the `spring.ants` prefix names the implementation,
  so every entry under `spring.ants.<name>` becomes a named `*gopool.Pool`
  bean; there is no `backend` discriminator.
* **Pluggable `Driver` bean**: replace pool construction by providing a named
  `StarterAnts.Driver` bean and selecting it per pool via
  `spring.ants.<name>.driver`. The bundled `DefaultDriver` is registered
  unconditionally, so an empty `driver` only works while it is the sole
  `Driver` bean. A Driver returns the family's
  `*gopool.Pool` around its backend: task semantics and metrics belong to
  the family type and cannot be skipped.
* **Built-in OTel metrics (`Observer`)**: automatically exports
  `ants.submit.total{instance,status}` and per-pool gauges
  (`ants.pool.cap`, `ants.pool.running`, `ants.pool.free`, `ants.pool.waiting`)
  through `NewOTelObserver()` (`gs.OnMissingBean[Observer]()`), replaceable by
  providing a custom `Observer` bean.
* **Clean shutdown**: the destroy hook calls `Release()`, stopping the purge goroutine and reclaiming
  workers; the default OTel observer (bean `ants.observer`, exported as `Observer` and
  `gs.PreStopper`) unregisters every pool's gauge callback in its `PreStop`.
