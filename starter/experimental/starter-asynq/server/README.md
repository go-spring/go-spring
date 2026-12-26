# starter-asynq/server

[English](README.md) | [中文](README_CN.md)

`starter-asynq/server` is the inbound (worker) half of the Asynq starter: one
`gs.Server` worker bean per `spring.asynq.server.<name>` entry, consuming tasks
from Redis and running the handlers the application registers. The producer half
is `go-spring.org/starter-asynq/client`, imported independently.

## Installation

```bash
go get go-spring.org/starter-asynq
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-asynq/server"
```

### 2. Configure

```properties
spring.asynq.server.a.addr=127.0.0.1:6379
spring.asynq.server.a.concurrency=4
```

### 3. Inject

```go
type Service struct {
    Server *StarterAsynqServer.Server `autowire:"asynq.server.a"`
}
```

### 4. Use

```go
// Register the handler before the worker starts.
s.Server.RegisterHandler("examples/basic/:greet", func(ctx context.Context, t *asynq.Task) error {
    return nil
})
```

## Core Features

- **Worker server** — one `gs.Server` per configured instance; it starts with the
  gs lifecycle, triggers readiness once started, and drains on shutdown.
- **Graceful shutdown** — `Server` drains in-flight tasks up to `shutdown-timeout`
  on stop.
- **Health indicator** — an `asynq-server:<name>` probe sends Redis's own `PING`
  through a fresh client built from the instance's connection options.

## Advanced Features

**Multiple queues** — declare priority weights per queue:

```properties
spring.asynq.server.a.queues.critical=6
spring.asynq.server.a.queues.default=3
```

**Multiple instances** — additional `spring.asynq.server.<name>` entries, each an
independent worker. The prefix names the implementation, so every entry is an
instance and is bound directly (`conf.BindEach`): there is no family-wide default
bucket and no per-key fallback, so an entry carries everything it needs.

## Design Notes

* **The worker is a `gs.Server`, not a `gs.Runner`.** Go-Spring's `gs.Runner` is a
  startup-time, must-not-block interface; a long-running consumer belongs on
  `gs.Server`, so the worker never blocks startup and stops gracefully. It drives
  asynq's `Start` + wait-on-ctx rather than `asynq.Server.Run`, whose own signal
  handler would race Go-Spring's shutdown.
* **Register handlers any time before the worker runs.** `RegisterHandler` may be
  called after the constructor (for examples/basic/ from your own `Init`): the mux is built
  lazily on first use and shared with the running server.
* **Panics are recovered by asynq, not the starter.** asynq's processor guard
  recovers handler panics; the starter deliberately does not wrap handlers a second
  time.
