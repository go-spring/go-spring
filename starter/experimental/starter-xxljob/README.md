# starter-xxljob

[English](README.md) | [中文](README_CN.md)

`starter-xxljob` runs an [xxl-job](https://github.com/xuxueli/xxl-job)
executor: it speaks the executor protocol (registry / run / kill / log) to a
stock xxl-job admin over HTTP or HTTPS (the shared `tls.*` block), hand-rolled
with zero third-party dependencies.

## Installation

```bash
go get go-spring.org/starter-xxljob
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-xxljob"
```

### 2. Configure

The prefix names the implementation, so every entry under `spring.xxljob` is an
instance; there is no `backend` discriminator.

```properties
spring.xxljob.a.app-name=go-spring-demo
spring.xxljob.a.admin-addresses=http://127.0.0.1:8080/xxl-job-admin
spring.xxljob.a.port=9999
# Shared tls block (off by default); an HTTPS admin with a private certificate needs its CA:
# spring.xxljob.a.tls.enabled=true
# spring.xxljob.a.tls.ca-file=/etc/certs/internal-ca.pem
```

### 3. Inject & register a handler

```go
type Service struct {
    Executor *StarterXXLJob.Executor `autowire:"a"`
}

func (s *Service) Init() error {
    s.Executor.RegisterHandler("demoJob", func(ctx context.Context, param string) error {
        return nil // return an error to report failure to the admin
    })
    return nil
}
```

## Core Features

- **Executor protocol** — /run /beat /idleBeat /kill /log callback server,
  plus the registry/heartbeat/remove loop against the admin.
- **Cancellable tasks** — /kill cancels a running handler's context; a panic
  is recovered through the shared panic chain.
- **Zero dependencies** — the protocol is the API, no SDK.
- **TLS** — the shared `tls.*` block covers every executor→admin call; off by
  default: the calls then go through the executor's own clone of the default
  transport.

## Advanced Features

**Multiple executors** — additional `spring.xxljob.<name>` entries, each with its
own callback port and handler registry. The prefix names the implementation, so
every entry is an instance and is bound directly (`conf.BindEach`): there is no
family-wide default bucket and no per-key fallback.

## Design Notes

* **The callback port is required, with no default.** The admin must dial back
  into the executor to trigger jobs, so the port is an explicit operator decision.
* **The protocol is a deliberate subset.** Registry / heartbeat / `/run` /
  `/idleBeat` / `/kill` / `/log` plus the `/api/callback` post-back. Broadcast /
  sharding (`broadcastIndex` / `broadcastTotal`) is parsed but not acted on, and
  GLUE (shell / python) execution is out of scope — those jobs need an external
  handler.
* **Registration lives with the server.** The registry / heartbeat / remove loop
  runs inside the executor's `Run` lifecycle and de-registers on shutdown. Admin POST failures
  (transport errors or non-2xx) are logged. Every call to the admin is bounded by a
  10s timeout, so an admin that stops answering cannot stall the loop.
* **Health probes the callback listener.** The indicator GETs the executor's own `/beat` endpoint
  and is DOWN before `Run` binds the listener or after it stops.
* **A task is a goroutine with a cancellable context.** `/kill` cancels the
  running handler, and a handler panic is converted to a `500` callback rather
  than crashing the executor.
