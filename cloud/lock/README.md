# lock

[English](README.md) | [中文](README_CN.md)

`lock` answers the multi-replica question *"may this replica run this
exclusive piece of work right now?"* — for scheduled jobs, singleton workers,
one-off migrations, and anything that must run at most once at a time across a
deployment. It provides distributed locking and leader election behind one
`Locker` interface, backed by Redis / etcd / Consul / Kubernetes-Lease starters
or the bundled in-process `MemoryLocker`.

## Installation

```
go get go-spring.org/cloud
```

## Quick start: guard a critical section

```go
import (
    "context"
    "time"

    "go-spring.org/cloud/lock"
)

locker := lock.NewMemoryLocker()          // swap for any starter-provided Locker
defer locker.Close()

l, err := locker.Acquire(context.Background(), "jobs/rollup",
    lock.WithTTL(30*time.Second))
if err != nil {
    return err
}
defer l.Unlock(context.Background())

select {
case <-l.Lost():
    // lease expired or renewal failed — abort the work
default:
    // do exclusive work
}
```

Long-running work should keep selecting on `Lost()` inside the loop, not check
it once: `Lost()` is the mandatory abort signal for every lease-based backend.

## TryAcquire: skip when contended

`Acquire` blocks and retries while the lock is held elsewhere. When the right
behavior is "skip this run", use `TryAcquire`:

```go
l, ok, err := locker.TryAcquire(ctx, "jobs/rollup")
if err != nil {
    return err // backend failure, distinct from contention
}
if !ok {
    return nil // another replica owns it — skip
}
defer l.Unlock(ctx)
```

## The Lock handle

| Member | Semantics |
|---|---|
| `Key()` | the service key this lock guards |
| `Token()` | unique fencing token for this acquisition; a downstream store can reject writes from a stale holder |
| `Unlock(ctx)` | idempotent — releasing an already-released or expired lock returns nil; `ErrNotHeld` only when the backend can prove takeover by someone else |
| `Lost()` | closed when the lease expires or renewal fails |

Every `Acquire` returns a new fencing token. There are no re-entrant locks —
distributed re-entrance is a footgun; build it on top if you truly need it.

## Options and timing precedence

```go
locker.Acquire(ctx, key,
    lock.WithTTL(10*time.Second),        // lease duration; default 30s
    lock.WithRenewInterval(3*time.Second), // default TTL/3; negative disables renew
    lock.WithRetryInterval(200*time.Millisecond), // Acquire retry pace; default 100ms
    lock.WithToken("worker-42"),         // explicit fencing token; default random 16-byte hex
)
```

Timing comes from three layers, resolved once so every backend composes them
identically:

```
per-acquisition Option  >  starter DefaultOptions  >  package default
```

A starter's `spring.lock.<name>.ttl` (on an entry whose `backend` names it) is an *overridable default*: it fills in
what the caller left unset, and a per-call `WithTTL` always wins. A negative
`WithRenewInterval` (auto-renew disabled) survives the layering. Backends call
`Resolve` at the top of `Acquire`/`TryAcquire` to get this precedence; a
backend with no starter-level knobs passes a zero `DefaultOptions` (which
composes exactly like `Apply`). Use `Resolve`, not `Apply`: `Apply` normalizes a
zero TTL to 30s, so a backend could no longer tell "the caller asked for 30s"
from "nothing was passed".

Pick TTL deliberately: it is the maximum blast radius of a crashed holder.
Auto-renew keeps a live holder's lease alive; when renew fails, `Lost()` fires.

## Leader election

`Election` builds leader election on top of any `Locker` — the same code
elects a leader whether backed by Redis, etcd, Consul or in-memory. It is
deliberately not delegated to etcd/consul-native election, so behavior is
identical across backends.

```go
// Declare the election as a container-managed bean: the Runner starts the
// campaign during startup and the destroy hook waits for the lock to be
// released on shutdown.
gs.Provide(func(l lock.Locker) (*lock.ElectionRunner, error) {
    return lock.NewElectionRunner(lock.ElectionConfig{
        Locker: l,
        Key:    "leaders/reporter",
        TTL:    15 * time.Second,
        OnStartedLeading: func(ctx context.Context) {
            // leader work; ctx is cancelled on loss — honour it and return
            <-ctx.Done()
        },
        OnStoppedLeading: func() { /* cleanup */ },
    })
}).As[gs.Runner]().Destroy((*lock.ElectionRunner).Stop)
```

- `ElectionRunner.Run` starts the blocking `Election.Run` loop on its own
  goroutine and returns immediately, so the campaign begins during startup
  without blocking it. `Stop` waits for the loop to return, so the leader work
  has stopped and the lock released before exit. Resignation is driven by the
  application context being cancelled; the callbacks are the notification and
  `IsLeader()` is the instantaneous query.
- Outside a container (tests, one-off tools), call `NewElection` directly and
  run its `Run(ctx)` on your own goroutine.
- `IsLeader()` reports current leadership.
- On lease loss the term context is cancelled first, then `Run` waits for
  `OnStartedLeading` to return, then unlocks — always in that order — before
  re-campaigning. `RetryInterval` also paces how often a follower
  re-campaigns.
- `NewElection` and `NewElectionRunner` return an error on missing
  `Locker`/`Key`: a misconfigured election can never elect anyone; fail fast.

## Backends

`Locker` is the seam. Unlike `discovery` there is no global string-keyed
driver registry, because a lock backend needs a live client (Redis connection,
etcd client, ...) rather than a declarative policy. Each starter builds its
client and exports one `Locker` bean; business code injects `lock.Locker` and
never changes.

| Backend | Module |
|---|---|
| Redis | `starter-lock-redis` |
| etcd | `starter-lock-etcd` |
| Consul | `starter-lock-consul` |
| Kubernetes Lease (`coordination.k8s.io`) | `starter-lock-k8s` |
| In-process (tests / single node) | `lock.NewMemoryLocker()` or `starter-lock-memory` |

Switching backend is a blank-import swap plus one config value. Backends may
also coexist: the implementation is a VALUE of each entry
(`spring.lock.<name>.backend=redis`), each starter claims the entries
naming it (`conf.BindByBackend`) and registers a bean under the plain
`<name>`, so `autowire:"jobs"` and `autowire:"demo"` can live in one process. The K8s backend needs no external
middleware beyond the in-cluster control plane and exposes no starter-level
timing config — its knobs are the per-call `Option`s, identical to the other
backends.

## Observability

Every backend registers the concrete `lock.ObservedLocker` as its bean (exported
as `Locker` at registration), so no backend carries instrumentation of its own.
Each lock starter builds it with its backend's system value; the fields are open,
so the unobserved backend stays reachable:

```go
locker := &lock.ObservedLocker{Locker: inner, System: "redis", Observer: obs}
```

Every operation (`acquire`, `try_acquire`, `unlock`) gets a client span, a
`lock.operation.total` count, a `lock.operation.duration` datapoint, and an
access log on `_app_lock_access`. They share the backend as `system` and an
outcome as `status` — `ok`, `missed`, `error` or `not_held` — so one dashboard
covers all four backends and a metric can never disagree with the log line
beside it.

The handle `Acquire` returns is observed too. `lock.held` is a gauge of the
locks currently held through this locker, and `lock.lost.total` counts the
leases lost while the caller was still working — the failure a distributed lock
exists to prevent, and the one that otherwise surfaces as duplicate work. An
ordinary `Unlock` closes the same channel but is not counted, so the number
means what it says.

Backend-native telemetry (Redis commands, etcd revisions, apiserver round-trips)
is deliberately not mirrored here: the wrapper builds the parent span and passes
its context down, so the client library's own instrumentation nests underneath
it in the same trace. The lock key stays on spans and logs only — never on a
metric, where its cardinality would be unbounded.

One gap is structural rather than a choice: leases are renewed inside each
backend, and renewal never crosses the `Locker` interface, so a failing renewal
is visible only through its outcome — `lock.lost.total`. Reporting the attempts
themselves would take a hook in all four starters, which is not worth paying
until the loss counter proves insufficient.

Acquire's wait is another structural blind spot, for a different reason: the
backends wait heterogeneously. etcd and consul block on the backend's native
watch/session wait (event-driven, no polling — not degradable), while redis,
k8s and MemoryLocker poll at `RetryInterval`. So one blocked acquire surfaces
as a single `lock.operation.duration` datapoint (which already includes the
wait); per-attempt counts exist nowhere, unifying them into a polling template
would downgrade the native waiters, and per-backend hooks are the hand-rolled
path this package rejected.

Without starter-otel the global providers are no-ops, so the wrapper adds
negligible overhead and changes no behavior. Observation is part of the locker's
contract — every backend starter wraps unconditionally; there is no switch.

## Writing a backend

```go
type myLocker struct{ /* live client */ }

func (b *myLocker) Acquire(ctx context.Context, key string, opts ...lock.Option) (lock.Lock, error) {
    o := lock.Resolve(b.defaults, opts...) // keeps starter/per-call precedence
    // take the lease, start auto-renew, return a handle whose Lost() closes
    // on renewal failure or expiry
}
```

Contracts to honor:

- `Unlock` is idempotent; `ErrNotHeld` only on provable takeover.
- Fencing token is a required non-empty string.
- `Lost()` must close when the lease is gone — the critical section's abort
  signal.
- Concurrency-safe `Locker` and `Lock`; `Close` releases backend resources,
  not handed-out locks.

## Example

A runnable, self-asserting demo lives in [`examples/basic/`](examples/basic/):

```
cd cloud/lock/examples/basic && go run .
```

It is wired the way a real application is: the locker arrives from
configuration ("spring.lock.demo") through starter-lock-memory,
business code injects `lock.Locker` and never knows the backend — swap the
blank import to a backed starter and the same code runs against Redis/etcd.
The demo covers a guarded critical section, a contended TryAcquire skip, and
a container-managed leader election that becomes leader; it then exits through
graceful shutdown.
