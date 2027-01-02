# starter-lock-consul

[English](README.md) | [中文](README_CN.md)

`starter-lock-consul` integrates [Consul](https://www.consul.io/) as a
**distributed-lock backend** for the framework-agnostic `lock.Locker`
abstraction in
[`go-spring.org/cloud/lock`](../../cloud/lock). Blank-importing this starter
registers one `lock.Locker` bean — named by the instance's own name — for every
`spring.lock.<name>` entry whose `backend` is `consul`, each backed by
a Consul session with automatic renewal.

Because the injected type is the neutral `lock.Locker` interface, switching
between the Redis, etcd and Consul backends is a one-line blank-import swap —
no application code changes.

## Installation

```bash
go get go-spring.org/starter-lock-consul
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-lock-consul"
```

### 2. Configure a lock instance

Add one entry per named instance (with `backend=consul`) in your
[configuration file](examples/basic/conf/app.properties):

```properties
spring.lock.jobs.backend=consul
spring.lock.jobs.address=127.0.0.1:8500
spring.lock.jobs.ttl=30s
spring.lock.jobs.key-prefix=demo/lock/
```

### 3. Inject and use `lock.Locker`

```go
import "go-spring.org/cloud/lock"

type Service struct {
    Locker lock.Locker `autowire:"jobs"`
}

func (s *Service) Run(ctx context.Context) error {
    l, ok, err := s.Locker.TryAcquire(ctx, "nightly-sync")
    if err != nil {
        return err
    }
    if !ok {
        return nil // another replica is running it
    }
    defer l.Unlock(ctx)

    select {
    case <-l.Lost():
        return errors.New("lost lock, aborting")
    default:
    }
    return doWork(ctx)
}
```

## Configuration

All keys live under `spring.lock.<name>`; the entry declares
`backend=consul` and the bean is named by `<name>` alone.

> **Migration (2026-11):** entries moved from
> `spring.lock.consul.<name>` to `spring.lock.<name>` +
> `backend=consul`, and the bean name dropped its `consul.` prefix.

| Key                | Default  | Description                                                                            |
|--------------------|----------|----------------------------------------------------------------------------------------|
| `backend`          | required | Must be `consul`; this is how the starter claims the instance.                          |
| `address`          | required | Consul agent endpoint, e.g. `127.0.0.1:8500`. Fail-fast at startup when empty.         |
| `scheme`           | `http`   | `http` or `https`. Auto-promoted to `https` when `tls.enabled=true` and left as `http`.|
| `token`            | (empty)  | Consul ACL token used by the API client (distinct from the per-lock fencing token).    |
| `ttl`              | `30s`    | Session TTL. The starter clamps it to Consul's `[10s, 86400s]` window; auto-renewed behind `api.Lock`.         |
| `monitor-retries`  | `5`      | Leadership-monitor retries over transient consistency errors. `0` restores consul's default (Lost fires on the first error). |
| `monitor-retry-time` | `2s`   | Delay between monitor retries. |
| `key-prefix`       | `lock/`  | Prepended to every lock key so many apps can share a Consul cluster.                   |
| `ping`             | `false`  | Startup probe: one catalog read — proves the agent is reachable and the token is valid, and nothing more. Off by default so an agent that is not up yet does not block startup. |
| `ping-timeout` | `1500ms` | Budget of the `ping` startup probe: a single read. Raise it only for a genuinely slow agent. |
| `health`           | `true`   | Contribute a `health.Indicator` bean for this instance (readiness/startup via starter-actuator). `false` keeps it out of the aggregated report. |
| `tls.enabled`      | `false`  | Turn on TLS to the Consul agent.                                                       |
| `tls.server-name`  | (empty)  | Overrides the server name checked against the presented certificate.                   |
| `tls.ca-file`      | (empty)  | PEM bundle of CAs used to verify the agent's cert.                                     |
| `tls.cert-file`    | (empty)  | Client certificate for mutual TLS.                                                     |
| `tls.key-file`     | (empty)  | Client key for mutual TLS.                                                             |

## Leader Election

Any `lock.Locker` composes with `lock.NewElection`, so the same election code
runs over any registered backend:

```go
e, err := lock.NewElection(lock.ElectionConfig{
    Locker: locker,
    Key:    "singleton-worker",
    OnStartedLeading: func(ctx context.Context) {
        // I'm the leader until ctx is cancelled.
    },
})
if err != nil {
    panic(err)
}
go e.Run(ctx)
```

## How It Works

- Each instance owns its own `*consul/api.Client`, built from the bound `Config`.
- Every `Acquire` / `TryAcquire` builds a fresh `*api.Lock` with the configured
  `SessionTTL`; Consul auto-renews the session while the handle is alive.
- `renew-interval` does not apply: Consul renews at TTL/2 inside `api.Lock`, so a
  positive per-call `lock.WithRenewInterval` is a no-op, while a negative one
  (disable auto-renew) is rejected.
- The `<-chan struct{}` returned by `api.Lock.Lock` is used verbatim as the
  handle's `Lost()` channel, so a session invalidation or agent partition is
  observable to the critical section.
- `Unlock` releases the lock and destroys its session; it is idempotent and
  treats `api.ErrLockNotHeld` as a benign "already released" signal.

## Log tag

Runtime logs from `cloud/lock` carry the tag `_app_lock_access` (the lock access log — every
acquire, try_acquire and unlock, plus a lease lost while the lock was still in use). Tune them
independently of the main log by binding a logger to the tag:

```properties
logger.lock_access.type=Logger
logger.lock_access.level=WARN
logger.lock_access.tag=_app_lock_access
```

## Design Notes

* **Self-contained client — there is no `client=` key.** Consul exposes no shared
  client the way `starter-redigo` does, so each instance builds and owns its own
  `*consul/api.Client` from the bound config and closes it on destroy. This starter
  cannot reuse an application-provided connection.
* **The session TTL is clamped to Consul's window.** A Consul session only accepts a
  TTL in `[10s, 86400s]`; a configured (or per-call) value outside it is clamped —
  up from below 10s, down from above 24h — so a short TTL still boots instead of
  failing session creation. The effective, clamped TTL is what runs.
* **`scheme=https` is not TLS.** `scheme` only selects the URL scheme; a working TLS
  connection needs `tls.enabled=true` plus the cert/CA fields. Setting only
  `scheme=https` fails to dial.
