# cache

[English](README.md) | [中文](README_CN.md)

`cache` is a key/value caching abstraction with pluggable backends. You
declare the cache in config (`spring.cache`); a backend starter (redigo,
bigcache) supplies the implementation.

## Quick start

With starter-redigo:

```properties
# a redis client bean named "main"
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
# expose it as a cache.Cache bean named "main"
spring.cache.primary.driver=redigo:main
```

Other drivers: `redigo:<pool>`, `bigcache:<instance>`.
The beanID after the colon names the backend client bean to wrap, and the
cache bean is registered under the same name, so inject it by that name. The
`spring.cache.<key>` slot is just an iteration key; the beanID is the cache's
identity.

## Use

```go
type User struct{ Name string }

// typed. val must be a pointer. The codec is fixed at construction
// (New(bc, WithCodec(...))); default is JSON.
err := c.Get(ctx, "user:42", &user)        // cache.ErrMiss if absent
_  = c.Set(ctx, "user:42", user, 300)      // ttl in whole seconds

// the rare entry in a different format: the same WithCodec option,
// passed to that one call instead of New.
_ = c.Set(ctx, "icon:42", icon, 0, cache.WithCodec(gobCodec))
err = c.Get(ctx, "icon:42", &icon, cache.WithCodec(gobCodec))

// raw bytes, bypassing the codec, when the caller already holds bytes.
b, err := c.GetBytes(ctx, "icon:42")       // (nil, cache.ErrMiss) if absent
_  = c.SetBytes(ctx, "icon:42", png, 0)    // non-positive ttl = no expiry
_  = c.Delete(ctx, "user:42")              // deleting an absent key is fine
```

### Miss vs failure

A missing key returns the sentinel `ErrMiss`, not a backend error. Each
backend maps its native "key absent" (redis.Nil, memcache.ErrCacheMiss,
bigcache.ErrEntryNotFound) onto it, so a read-through works without
backend-specific error handling:

```go
err := c.Get(ctx, key, &v)
if errors.Is(err, cache.ErrMiss) {
    v, err = loadFromSource(ctx, key)      // fall through only on a real miss
    _ = c.Set(ctx, key, v, 300)
}
```

### Read-through with coalescing

`Load` packages that fall-through for a typed value and coalesces concurrent
misses: on a hot key expiring under load, one caller queries the source and the
rest wait for its result instead of each querying too. The coalescing state
lives on the `Cache` bean itself, so there is no second object to construct or
inject — inject the cache and call the function.

```go
u, err := cache.Load(ctx, c, "user:42", 300, func(ctx context.Context) (User, error) {
    return loadFromSource(ctx, 42)
})
```

The limits are part of the contract: coalescing is per key, per `Cache`, per
process — it is in-flight only and keeps no local copy of the value, so it is
not a second cache tier. A failed load writes nothing (no negative caching),
and the error is shared by every waiter. A successful load whose cache write
then fails still returns the value — the store is best-effort, and the failed
set is what the cache's own metrics record. A cached value that cannot be
decoded is treated as a miss: it is evicted and the source is queried again,
so one corrupt entry cannot fail every read. There is no refresh-ahead: the
backend seam exposes no remaining TTL.

### TTL semantics

The ttl is a whole number of seconds; a non-positive value means the entry does
not expire. A backend that supports per-entry ttl (redigo) applies it.
bigcache cannot - it expires entries by the global
`LifeWindow` set at construction - so it ignores the argument and says so in
its own docs; it does not panic.

## Observability

`New` wraps every backend in an observability decorator, so every operation —
typed or promoted — records the same signals under the
`go-spring.org/cloud/cache` meter/tracer:

- `cache.operation.total` — counter by exclusive `status` per `operation`
  (`get`: `hit`/`miss`/`error`; `set`/`delete`: `ok`/`error`). Summed over
  status it equals the operations executed; hit rate is
  `rate(get.hit) / rate(get.hit + get.miss)`.
- `cache.operation.duration` — histogram over the same `operation` × `status`.
  It is recorded here and not only by the backend clients because their
  `db.client.operation.duration` cannot split a hit from a miss, and the two
  have different latency profiles.
- No span of its own. The decorator contributes `cache.operation` and `cache.key`
  to the call's span through the framework's span-attribute carrier, so they land
  on the span the backend's executor opens below it. The status is not among
  them: a miss is only known once the call returns, by which time the span is
  over — it stays the metric's dimension.

The unit of observation is the byte layer: a get that finds the bytes is a hit
even if a codec above this layer then fails to decode them. The key never
appears in a metric (unbounded cardinality) — the span only. No logs: cache calls
are too frequent for a per-call line, and backend errors keep being reported by
the backends' own instrumentation.

## Implementing a backend

Implement `ByteCache`, the three raw primitives a remote client maps 1:1 to
its native API. Typed access is not the backend's concern: `Cache` embeds a
`ByteCache`, adds the codec layer once, and promotes the raw methods
unchanged.

```go
type ByteCache interface {
    GetBytes(ctx context.Context, key string) ([]byte, error) // (nil, ErrMiss) when absent
    // ttlSeconds is a whole number of seconds; non-positive means no expiry.
    SetBytes(ctx context.Context, key string, val []byte, ttlSeconds int) error
    Delete(ctx context.Context, key string) error
}
```

Implementations must be safe for concurrent use. To make the backend available
to `spring.cache`, register a driver in starter-cache with
`RegisterDriver("my-backend", ...)`. A driver is a bean-builder factory: given
the backend client's bean name it returns the module that provides the
`Cache` bean, so neither this package nor the driver imports a concrete client
type.

A custom serialization format does not need a new backend. `WithCodec` decides
the codec wherever it appears: passed to `New` it fixes the whole cache's
format (default JSON); passed to a single `Get`/`Set` it covers the rare entry
whose format differs from the rest. A mismatched codec fails on decode instead
of corrupting data silently.

## Wrapping a concrete-typed backend: the InnerCache chain

Hollowing a client into an `InnerCache`-headed chain — an interface the wrapper's
internals run through — applies only to a component whose **raw client is
delivered as a concrete type**. That is the whole judgement:

- **Concrete type** (a `*bigcache.BigCache`) → hollow it out,
  exposing an `InnerCache` interface as the single seam the chain is built on.
- **Already an interface, or carrying a native hook** (redigo's
  `Conn`, gRPC's `ClientConn`, a gorm `Plugin`, mongo's
  `CommandMonitor`, kgo's `kotel`) → wrap or use the hook directly; the user can
  already build their own onion, so a second seam is duplicate construction.

The chain's shape:

- The shell embeds the chain head (so the command methods are promoted directly)
  plus an exported field for the raw object — a **read-only handle** for a chain
  builder / `Driver` to assemble through, never to reassign or to run commands
  on. The shell carries zero feature knowledge; one layer, one job.
- `Release()` is the teardown protocol: each layer releases its own resources
  and tears down the layer under it, and only the tail closes the instance. The
  shell's own `Destroy` was deleted — `Close()` is the head's `Release()`,
  doubling as the gs destroy.
- **Reassembly** is `c.InnerClient = myLayer{c.InnerClient}` — no extra handle, no
  constructor. A layer's rewritten key flows naturally into the identity /
  observation layer, and governance keeps protecting the layers below. The
  earlier "shallow close + full reassembly" protocol is retired.
- Replacing an observation head over a still-live instance needs no shallow
  release: a registration under the same instance replaces the previous
  callback, and the observer ends every registration at shutdown from its PreStop.
- An in-process cache is two layers: `ObsCache` (all observability, per-call
  counters + gauge, holding the raw `statObserver`; its `Release` forwards — the
  registration is replaced per instance and ended at shutdown) → `RawCache`
  (a pure adapter, dropping ctx; `Release()` closes the instance).
  An RPC-shaped client is three: `ObsClient` (identity; declares a
  `chain.Operation`) → `GuardClient` (governance; the executor's construction /
  use / release all live in the layer) → `RawClient`.
- The whole command surface goes into the interface, and a generic guard must be a
  free function (Go methods cannot take type parameters).
- Multi-round intermediate forms that were rejected, not to be raised again:
  constructor-injected chains (forces the user off the default `Driver`), an
  observation field hung on the shell (an impure shell), a registry keyed by
  instance, and `RawCache` holding a registry (cross-layer pollution).

The MQ family adds one general lesson: a per-delivery consume pipeline
(extract → declare → exec) runs in the opposite direction from a chain, so it
cannot go on one — keep a fused wrapper (`Client.execute` / `GuardedConsume`). A
chain takes only **synchronous publish** commands, not async produce; hollowing a
bare bean + `sync.Map` registry means introducing a wrapper entity and a
bean-type change (accepted under `experimental`).

## The wrapper surface

A cache wrapper never grows a `Reset`-like destructive method. `Reset` (clear
everything) has no place on the cache's face:

- `StarterBigCache.Cache.Reset()` was deleted and must never come back; other
  cache starters' wrappers follow the same rule.
- Pass-through methods are introspection only (`Len` / `Stats` / `Iterator`, …);
  `Reset` / `FlushAll` are never among them. Emptying a cache is an operational
  action — rebuild the instance, or change the config — not a method call.
  (2026-10-04)

## Boundaries

- `Memory` is a test and single-node helper, not a production backend; use
  bigcache for an in-process tier. No `MultiLevel`, no aspect bridge; other
  adapters belong to their callers.
- No stampede protection, async refresh, or negative caching. Those are caller
  policies, not interface features.
- The package imports no IoC concepts. The driver registry and the
  `spring.cache` module live in starter-cache; importing a backend starter is
  what activates the wiring.

## Installation

```
go get go-spring.org/cloud
```
