# starter-asynq/client

[English](README.md) | [中文](README_CN.md)

`starter-asynq/client` is the outbound (producer) half of the Asynq starter: one
enqueue `Client` bean per `spring.asynq.client.<name>` entry. The worker half is
`go-spring.org/starter-asynq/server`, imported independently.

## Installation

```bash
go get go-spring.org/starter-asynq
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-asynq/client"
```

### 2. Configure

```properties
spring.asynq.client.a.addr=127.0.0.1:6379
spring.asynq.client.a.db=0
```

### 3. Inject

```go
type Service struct {
    Client *StarterAsynqClient.Client `autowire:"a"`
}
```

### 4. Use

```go
_, err := s.Client.Enqueue(ctx, asynq.NewTask("examples/basic/:greet", payload), asynq.Queue("default"))
```

## Core Features

- **Governance on enqueue** — the constructor takes the required `*outbound.Runtime`
  and builds an executor for the `asynq:<addr>` service label. `Client.Enqueue` runs
  under that executor: rate limiting, circuit breaking, timeout and retry follow the
  pushed governance rules, while the observe wrapper emits the span, the metrics and
  the access log.
- **Health indicator** — an `asynq-client:<name>` probe sends Redis's own `PING`
  through a fresh client built from the instance's connection options.

## Advanced Features

**Multiple instances** — additional `spring.asynq.client.<name>` entries, each an
independent producer. The prefix names the implementation, so every entry is an
instance and is bound directly (`conf.BindEach`): there is no family-wide default
bucket and no per-key fallback, so an entry carries everything it needs.

## Observability

The starter **declares** what each enqueue is (`client.go`): the span name `enqueue`, the
`messaging.system`/`messaging.operation` labels, and the task type as `messaging.destination.name`
span/log detail. The signals themselves are emitted by the executor's observe wrapper — the one
point on the call path that sees a whole call, retries included — so beside the call-level
`messaging.client.operation.duration` histogram every call also reports an attempt-level
`messaging.client.attempt.duration` one, plus the `messaging.client.active_requests` gauge, the
`resilience.client.calls` counter and an access log tagged `_app_asynq_access`. All of it is a no-op
unless `starter-otel` installs providers.

## Design Notes

* **The wrapper's `Enqueue` is the governed path.** The embedded `*asynq.Client`
  promotes every upstream enqueue method unchanged; those methods bypass the
  executor, so call `Client.Enqueue`.
* **The payload is your own `[]byte`.** Serialization, retry/queue policy (asynq
  `Options` pass through unchanged) and cron scheduling are asynq's own concerns —
  configure them through asynq's API, not starter config.
* **A custom `Driver` replaces only client connection assembly**; governance stays
  in the publisher bean, one step up.
