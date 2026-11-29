# starter-ants

[English](README.md) | [中文](README_CN.md)

`starter-ants` provides an in-process goroutine-pool wrapper based on
[ants](https://github.com/panjf2000/ants) for Go-Spring applications.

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
import "github.com/panjf2000/ants/v2"

type Service struct {
    Pool *ants.Pool `autowire:"main"`
}
```

### 4. Use the ants Pool

```go
err := s.Pool.Submit(func() {
    // do work on a pooled goroutine
})
```

## Core Features

The [main.go](example/main.go) program demonstrates and asserts three core ants operations:

* **Submit** — dispatch tasks onto pooled goroutines and confirm they all run.
* **Instance isolation** — two named pools are fully independent, proven by their
  distinct capacities coming from configuration.
* **Nonblocking overload** — a full pool configured as nonblocking returns
  `ErrPoolOverload` from `Submit` instead of blocking.

## Advanced Features

* **Supports multiple ants pools**: the `spring.ants` prefix names the
  implementation, so every entry under `spring.ants.<name>` is a pool; reference
  them by name. There is no `backend` discriminator.
* **Support ants extensions**: extend pool creation by implementing the `Driver` interface.
* **Panic handling**: a panicking task is caught by the pool and reported through
  the shared goutil panic chain (structured log via go-spring.org/log), the same
  stream goroutine/handler/job panics use. Custom panic handling goes through a
  custom `Driver` bean.
* **Runtime pool metrics**: read `pool.Running()`, `pool.Free()`, and
  `pool.Cap()` straight off the pool (no OTel) to monitor utilization.
* **Graceful shutdown**: the destroy callback calls `Release()`, stopping the
  background purge goroutine and reclaiming all workers.
