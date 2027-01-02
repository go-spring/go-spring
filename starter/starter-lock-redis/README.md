# starter-lock-redis

[English](README.md) | [中文](README_CN.md)

`starter-lock-redis` contributes a Redis-backed
[`lock.Locker`](../../cloud/lock) bean to a Go-Spring application, giving you
distributed locks and leader election over an existing Redis (single, sentinel,
or cluster) with no extra connection.

It is a lock capability backend (see
[starter/DESIGN.md](../DESIGN.md) §2.2): the starter exports no port and holds no
client of its own. It reuses the `*gredis.Client` bean registered by
`starter-redigo` and contributes a bean behind the framework-neutral
`lock.Locker` seam, so switching the lock backend to etcd or consul is a
blank-import swap — no business code changes.

## Installation

```bash
go get go-spring.org/starter-lock-redis
```

## Quick Start

### 1. Import both starters

```go
import (
    _ "go-spring.org/starter-redigo"
    _ "go-spring.org/starter-lock-redis"
)
```

### 2. Configure a Redis client, then a Locker that references it

```properties
# A Redis client managed by starter-redigo.
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# A Locker bound to that client. `client` is the redis instance name.
spring.lock.jobs.backend=redis
spring.lock.jobs.client=cache
spring.lock.jobs.ttl=30s
spring.lock.jobs.key-prefix=myapp:
```

The `client` property is **required**. Booting without it fails fast — the
starter refuses to silently default to some arbitrary Redis instance.

### 3. Inject `lock.Locker`

```go
import "go-spring.org/cloud/lock"

type Service struct {
    Lock lock.Locker `autowire:"jobs"`
}

func (s *Service) RunOnce(ctx context.Context) error {
    held, ok, err := s.Lock.TryAcquire(ctx, "nightly-report")
    if err != nil || !ok {
        return err
    }
    defer held.Unlock(ctx)
    // ...critical section...
    return nil
}
```

## Configuration

All keys sit under `spring.lock.<name>`:

| Key              | Default | Description                                                                                     |
|------------------|---------|-------------------------------------------------------------------------------------------------|
| `client`         | —       | **Required.** Name of the `*gredis.Client` bean under `spring.redis.<client>`.                |
| `ttl`            | `30s`   | Default lease TTL. Callers can override per acquisition with `lock.WithTTL`.                    |
| `renew-interval` | `0`     | Lease refresh interval. `0` → `ttl/3`; a negative value disables auto-renew.                    |
| `retry-interval` | `100ms` | Poll interval used by `Acquire` while the lock is contended.                                    |
| `key-prefix`     | *empty* | Prepended to every key so multiple apps can share a Redis instance without colliding.           |

## Leader election

Leader election is available on top of any `lock.Locker` via
[`lock.NewElection`](../../cloud/lock/election.go):

```go
el, err := lock.NewElection(lock.ElectionConfig{
    Locker: s.Lock,
    Key:    "scheduler-leader",
    OnStartedLeading: func(ctx context.Context) {
        // Run leader-only work; return promptly when ctx is cancelled.
    },
})
if err != nil {
    panic(err)
}
go el.Run(ctx)
```

Election is defined against the `Locker` interface, so it works identically
over Redis, etcd, consul, or the bundled in-memory locker.

## Guarantees

* **Correctness under contention** — Redis `SET NX PX` for acquisition;
  compare-and-DEL (Lua) for release, so a caller whose lease expired cannot
  accidentally free another owner's lock.
* **Idempotent `Unlock`** — the second (and later) `Unlock` call is a no-op;
  it only returns `lock.ErrNotHeld` when Redis proves another token now owns
  the key.
* **Loss signal** — the handle's `Lost()` channel closes the moment the renew
  loop detects the key is gone or has been taken over, so critical sections
  can bail out promptly.
* **Fail-fast configuration** — missing `client` refuses to boot instead of
  surfacing on the first `Acquire`.

## Single-Redis Redlock

This starter implements the single-node Redlock recipe. Multi-node Redlock is
intentionally not built in: sentinel failover / cluster HA cover the common
case, and stronger consistency needs are better served by the etcd or consul
lock backends (blank-import swap, same code).

## Log tag

Runtime logs from `cloud/lock` carry the tag `_app_lock_access` (the lock access log — every
acquire, try_acquire and unlock, plus a lease lost while the lock was still in use). Tune them
independently of the main log by binding a logger to the tag:

```properties
logger.lock_access.type=Logger
logger.lock_access.level=WARN
logger.lock_access.tag=_app_lock_access
```

## Testing

```bash
go test ./...              # unit tests: observe-wrapping contract, no Redis needed
cd examples/basic/ && ./check.sh   # self-asserting examples/basic/ against a real Redis
```

Unit tests cover the observed-locker contract (the bean is a `lock.ObservedLocker`
around the backend). Everything that needs a real server is proven by the
self-asserting [examples/basic/](examples/basic/): contention, key-prefix separation, idempotent
`Unlock`, token fencing after a takeover, auto-renew past the TTL, `Lost()` when
the key vanishes, blocking `Acquire`, and the single-winner concurrent
`TryAcquire` race. There is no `go test -tags integration` suite.

## Design Notes

* **The `*gredis.Client` is borrowed, never owned.** This starter reuses the bean named
  by `client=` and never closes it — its destroy hook only stops the background
  renewal goroutines it started. The connection's lifecycle belongs to
  `starter-redigo`.
* **There is no `driver=` key: the backend is chosen by blank import.** `cloud/lock`
  takes a *live* backend handle rather than a declarative driver string, so unlike
  `cloud/discovery` / `cloud/governance/dataplane/outbound/resilience` there is no package-level driver registry;
  swapping to etcd/consul/k8s is a blank-import change under the same `spring.lock`
  prefix.
* **Per-acquire knobs go through `lock.Option`, not config.** TTL, renew/retry
  intervals and the fencing token are per-call options; the config only supplies
  defaults, and the option set each backend honours differs — see each backend's
  docs.
* **A `Locker` is bound to exactly one Redis instance.** `client=` is explicit and
  required — there is no auto-detect — so two Redis instances mean two client beans
  and two lock instances.
