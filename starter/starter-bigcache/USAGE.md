# starter-bigcache Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Every behavior claim below is
verified against this starter's source (`starter.go`, `config.go`, `client.go`, `driver.go`,
`bytecache.go`, `observe.go`) and the self-asserting [examples/basic/](examples/basic/) — spot-checks are
given as `file:line`. **BigCache semantics — sharding, life-window eviction, the hard size
cap, byte-only values — are [the official README](https://github.com/allegro/bigcache)**;
everything below is go-spring's increment: the wiring, the config binding, the signal
vocabulary.

**Activation**: any `spring.bigcache.<name>` entry (`starter.go`). Each
entry creates one `*StarterBigCache.Cache` bean named
`<name>`. This is a purely in-process cache: no external dependency, no address, no pool, no
health indicator — there is no reachability to probe.

---

## 1. Complete worked project

The runnable project is [examples/basic/](examples/basic/); this is what it contains, in order.

### 1.1 Dependency

```bash
go get go-spring.org/starter-bigcache
```

**Prerequisite external systems: none.** The examples/basic/ is self-contained; `examples/basic/check.sh`
runs it and exits non-zero if any assertion fails.

### 1.2 Configuration

Copy [examples/basic/conf/app.properties](examples/basic/conf/app.properties) — five instances, sharing one family-level driver selection:

```properties
# driver.go registers one Driver bean, named "hook": it owns the assembly so it
# can reach bigcache.Config.OnRemove, which the starter does not bind. Every
# entry uses it, so the family names it once and no entry repeats driver=.
spring.bigcache.default-driver=hook

# The HTTP handlers in main.go are served by the http entry "api", whose Server
# bean (httpsvr.go) is named after it.
spring.http.api.addr=127.0.0.1:9090

# hot: the workhorse. Short retention; the other knobs keep their defaults
# (1024 shards, 10m life-window, stats on).
spring.bigcache.hot.life-window=1m

# cold: long-lived. A different life-window is the whole reason for a second
# instance - BigCache has no per-entry TTL.
spring.bigcache.cold.life-window=30m

# cleaned / uncleaned: the same 1s life-window, differing only in clean-window.
# They exist to pin down what life-window does and does not do: it marks an entry
# stale, but a Get never checks age - the cleaner is what removes the entry. So
# `cleaned` (cleaner on) stops serving it, and `uncleaned` (cleaner off) keeps
# serving it. Both are asserted in main.go.
spring.bigcache.cleaned.life-window=1s
spring.bigcache.cleaned.clean-window=100ms
spring.bigcache.uncleaned.life-window=1s
spring.bigcache.uncleaned.clean-window=0

# evict: tiny and hard-capped. Filling it past 1MB forces evictions, which is when
# the OnRemove hook the Driver installed fires.
spring.bigcache.evict.shards=2
spring.bigcache.evict.life-window=1m
spring.bigcache.evict.clean-window=0
spring.bigcache.evict.max-entries-in-window=4096
spring.bigcache.evict.max-entry-size=1024
spring.bigcache.evict.hard-max-cache-size=1

# --- Health / observability ------------------------------------------------
spring.actuator.addr=127.0.0.1:9370
spring.observability.service-name=bigcache-example
spring.observability.trace.exporter=stdout
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

Each entry writes only the values it wants; the rest take defaults, and there is no family-wide
default bucket for shared values. `spring.bigcache.default-driver` is the family-level selection key
(an instance cannot be named `default-driver`), not a shared-value bucket: every entry with an empty
`driver` is built through the Driver bean it names, and an entry's own `driver` overrides.

### 1.3 Code

```go
package main

import (
    "context"
    "errors"
    "fmt"
    "net/http"
    "time"

    "github.com/allegro/bigcache/v3"
    "go-spring.org/cloud/cache"
    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    StarterBigCache "go-spring.org/starter-bigcache"
    StarterHTTPServer "go-spring.org/starter-http/server"
)

// Inject the wrapper, one field per configured instance, keyed by bean name.
// The raw *bigcache.BigCache is not a bean and stays private to the starter.
type Service struct {
    Hot       *StarterBigCache.Cache `autowire:"hot"`
    Cold      *StarterBigCache.Cache `autowire:"cold"`
    Evict     *StarterBigCache.Cache `autowire:"evict"`
    Cleaned   *StarterBigCache.Cache `autowire:"cleaned"`
    Uncleaned *StarterBigCache.Cache `autowire:"uncleaned"`

    // The same `hot` instance through the cache abstraction, as bean "bigcache:hot".
    Cache *cache.Cache `autowire:"bigcache:hot"`
}

// webMux is mounted on the net/http server by apiServer (the Server bean "api") in httpsvr.go.
var webMux *http.ServeMux

func init() {
    gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
}

func main() {
    svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

    mux := http.NewServeMux()
    webMux = mux
    mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
        s := svrBean.Interface().(*Service)
        v, err := s.Hot.Get(r.Context(), "key")
        if err != nil {
            _, _ = w.Write([]byte(err.Error()))
            return
        }
        _, _ = w.Write(v)
    })
    mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
        s := svrBean.Interface().(*Service)
        if err := s.Hot.Set(r.Context(), "key", []byte("value")); err != nil {
            _, _ = w.Write([]byte(err.Error()))
            return
        }
        _, _ = w.Write([]byte("OK"))
    })

    smoke.Run(runTest) // self-assert then exit; -manual keeps the server running
}

func runTest(ctx context.Context, ts *struct {
    Svc          *Service `autowire:""`
    Addr         string   `value:"${spring.http.api.addr}"`
    ActuatorAddr string   `value:"${spring.actuator.addr}"`
}) {
    s := ts.Svc

    // SET/GET and DELETE + miss.
    if _, err := s.Hot.Set(ctx, "key", []byte("value")); err != nil {
        smoke.Fail("SET failed: %v", err)
    }
    if v, err := s.Hot.Get(ctx, "key"); err != nil || string(v) != "value" {
        smoke.Fail("GET failed: err=%v, v=%q", err, v)
    }
    _ = s.Hot.Delete(ctx, "key")
    if _, err := s.Hot.Get(ctx, "key"); !errors.Is(err, bigcache.ErrEntryNotFound) {
        smoke.Fail("expected entry-not-found after delete, got err: %v", err)
    }

    // Instances are independent: a key in `cold` is invisible through `hot`.
    if err := s.Cold.Set(ctx, "only-cold", []byte("cold-value")); err != nil {
        smoke.Fail("cold SET failed: %v", err)
    }
    if _, err := s.Hot.Get(ctx, "only-cold"); !errors.Is(err, bigcache.ErrEntryNotFound) {
        smoke.Fail("hot must not see cold's key, got err: %v", err)
    }

    // Through the cache abstraction: JSON-encoded, misses as cache.ErrMiss; the
    // per-call TTL is ignored (§3), so the value outlives the 1s it was given.
    if err := s.Cache.Set(ctx, "abstraction", "value", 1); err != nil {
        smoke.Fail("façade SET failed: %v", err)
    }
    time.Sleep(1100 * time.Millisecond)
    var av string
    if err := s.Cache.Get(ctx, "abstraction", &av); err != nil || av != "value" {
        smoke.Fail("per-call TTL must be ignored: err=%v, av=%v", err, av)
    }

    // Overflow the hard-capped `evict` cache (§4.2).
    big := make([]byte, 900)
    for i := range 4000 {
        if err := s.Evict.Set(ctx, fmt.Sprintf("k-%d", i), big); err != nil {
            smoke.Fail("evict SET failed: %v", err)
        }
    }

    // HTTP round-trip through the Server bean's mux.
    base := "http://" + ts.Addr
    smoke.Get(base + "/set").AssertBody("OK")
    smoke.Get(base + "/get").AssertBody("value")

    verifyObservability(ts.ActuatorAddr)
}
```

The full file (with Len/Iterator, life-window, statistics and observability assertions) is
[examples/basic/main.go](examples/basic/main.go); the custom `Driver` it registers lives in
[examples/basic/driver.go](examples/basic/driver.go) (§3.2), the `apiServer` Server bean in
[examples/basic/httpsvr.go](examples/basic/httpsvr.go), and the observability assertions in
[examples/basic/observability.go](examples/basic/observability.go).

### 1.4 Run and verify

```bash
cd examples/basic/ && ./check.sh      # runs the examples/basic/; exits non-zero on any failed assertion
```

To poke it by hand, run with `-manual` and use the two handlers:

```bash
go run . -manual
curl http://127.0.0.1:9090/set    # OK
curl http://127.0.0.1:9090/get    # value
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import _ "go-spring.org/starter-bigcache"
  └─ init() (observer.go):
       gs.Provide(NewOTelObserver).Name("bigcache.observer")
         .As[Observer]().As[gs.PreStopper]().Condition(gs.OnMissingBean[Observer]())
  └─ init() (starter.go):
       starter.Component("bigcache", Kind("bigcache"), Claims("${spring.bigcache}", ""), Config[Config]())
       gs.Provide(func(obs Observer) Driver { return DefaultDriver{Observe: obs} }).Name("DefaultDriver")
  └─ gs.Module(OnProperty("spring.bigcache")) fires when any spring.bigcache.* key exists
       └─ flatten.WithoutMapKeys(p, "spring.bigcache", []string{"default-driver"})
       └─ conf.BindEach(p, "${spring.bigcache}", func(name, c))
            ├─ r.Provide(newClient, ContextArg, ValueArg(name), ValueArg(c), TagArg(c.Driver))
            │     .Name(name).Destroy((*Cache).Close)
            └─ r.Provide(func(c *Cache, obs cache.Observer) *cache.Cache {
                   return cache.New(NewByteCache(c), cache.WithObserver(obs))
               }, TagArg(name)).Name("bigcache:" + name)   // lazy

gs.Run()
  ├─ ctor newClient → d.CreateClient(ctx, name, c)
  │    DefaultDriver.CreateClient:
  │      bigcache.DefaultConfig(LifeWindow) + the other six knobs → bigcache.New(ctx, conf)
  │      → NewCache(client, name, d.Observe)              // 3 args: raw + instance name + Observer
  │           → NewRawCache(client)                       // chain-tail adapter
  │           → NewObsCacheWith(tail, client, name, obs)  // observability layer
  │                → newStatObserverWith(client, name, obs)
  │                     obs == nil → metrics observation off for this cache
  │                     obs.ObserveStats(name, read) registers the stats callback (label instance=<name>)
  │      if wrapping fails, client.Close() runs before returning the error
  │    The bean is complete when the ctor returns: no Init step; the only thing that may
  │    touch the cache afterwards is SetCacheWrapper wrapping the chain head before traffic.
  ├─ *cache.Cache bean "bigcache:<name>" lazy — un-injected, it never instantiates
  └─ shutdown: the observer's PreStop unregisters every gauge callback at once;
       then the Destroy hook calls (*Cache).Close: ObsCache.Release → RawCache.Release → client.Close()
       (stops the background cleaner goroutine; Close is idempotent and returns the first result)
```

Two ordering facts worth knowing:

- **The gauge registration ends when shutdown begins, not inside `Close()`.** The observer
  replaces a registration for the same instance and ends every registration in its PreStop;
  `Close()` tears the chain down and closes the raw cache.
- **`Close()` is idempotent.** `Cache` uses `sync.Once` to run the teardown once and returns the
  first result on repeated calls; raw bigcache's close itself is not idempotent and this layer
  guards it. There is one close path — `Close()` — and the container's destroy registration is that
  same method.

### 2.2 The command surface — chained, because bigcache has no hook point

bigcache (unlike gorm) exposes no plugin or interceptor seam, so per-operation
observability can only come from the chain the wrapper runs its commands through — the
private chain (`SetCacheWrapper`). That decides the shape of the public type:

- `Get`/`Set`/`Delete` delegate to the private chain head (`ObsCache` by default) —
  the three operations that carry business traffic, each observed on its way down.
- Every other raw method (`Stats`, `Len`, `Capacity`, `KeyMetadata`, `Iterator`) is
  re-exposed as a plain pass-through delegation, deliberately unobserved.
- The raw `*bigcache.BigCache` stays private; reorganizing the chain is wrapping
  the head in a custom layer, not a bypass of it.

No executor sits under these calls: nothing here reaches out of the process, so there is no
protection to apply. The signals still come from these calls themselves — each opens its span,
records `bigcache.operation.total` and writes one access-log line. The starter consequently takes
no governance bean and no `*outbound.Runtime` — a seam with nothing behind it.

### 2.3 One `Get("key")` on a miss, layer by layer

```
c.Get(ctx, "key")                                                     [client.go:235]
      → chain head ObsCache.Get → obs.observe(ctx, "get", fn)  [observe.go:103]
          span "get" starts {bigcache.instance, bigcache.operation}
          run fn → RawCache.Get under it → client.Get("key") → bigcache.ErrEntryNotFound
          statusOf(err) → "ok"                 [observe.go:91]
              a miss is NOT a failure: the cache answered, the key was absent
          span attribute status="ok", span ends
          counter  bigcache.operation.total   {operation="get",status="ok",instance="hot"} += 1
          log line tag _app_bigcache_access   {instance, operation, status, duration_ms}
  returns bigcache.ErrEntryNotFound verbatim to the caller
```

The span carries only the instance, the operation and the status. The key never enters a metric
label — cache keys come from an open set, and one as a label would multiply the series without
bound ([observe.go:103-131](observe.go#L103-L131)).

---

## 3. Per-key behavior reference

All keys live under `spring.bigcache.<name>.` (`config.go`).

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | — | Driver bean name. Empty inherits `spring.bigcache.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Named bean missing → boot error; empty key with two `Driver` beans → boot ambiguity error. |
| `spring.bigcache.default-driver` | string | — | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `shards` | int | 1024 | Shard count; bigcache requires a power of two. | Non-power-of-two → `bigcache.New` fails at startup, naming the instance. |
| `life-window` | duration | 10m | How long an entry may live before it is **stale**. One value for the whole instance — not per entry. Truncated to whole seconds internally, and staleness is a strict `>`: an entry goes stale after more than `life-window` whole seconds. **A stale entry is still served** — see the ⚠ below. A negative value is rejected at bind time. | Short → churn; long → stale reads. |
| `clean-window` | duration | 1m | How often the background cleaner removes stale entries. This — not `life-window` — decides when a value stops being readable. 0 disables the cleaner goroutine. A negative value is rejected at bind time. | 0 → stale entries are served until capacity eviction removes them. |
| `max-entries-in-window` | int | 600000 | Pre-allocation hint only — no runtime cap. A negative value is rejected at bind time. | Under-guessed → realloc churn at startup. |
| `max-entry-size` | int | 500 | Pre-allocation hint for one entry, in bytes. A negative value is rejected at bind time. | Under-guessed → realloc churn. |
| `hard-max-cache-size` | int | 0 | Hard memory cap in MB; 0 = unlimited. A negative value is rejected at bind time. | Set without need → early eviction (oldest entries dropped). |
| `stats-enabled` | bool | **true** | Records per-key hit/miss/collision counters, readable via `Stats()`/`KeyMetadata()` and exported as the five `bigcache.hits`… gauges. **On by default, unlike bigcache's own `DefaultConfig`** — the starter's headline gauges read exactly this (`config.go`). | Off → those gauges are exported as a constant **zero**, not absent: a dashboard showing no hits would then mean the counter is off, not that the cache is cold. Off also drops the per-key bookkeeping bigcache keeps while it is on, which is the only reason to turn it off. |

**Driver selection** — `spring.bigcache.<name>.driver`
(`starter.go`): the starter registers its bundled `DefaultDriver` bean
unconditionally — the module registers the implementation, the config selects which one is
used. Empty = inherited from `spring.bigcache.default-driver` (the family-level key, set once in
an organization's baseline for "all our caches share a driver"); when that is empty too, the
single `Driver` bean in the container, which holds only while `DefaultDriver` is the only one;
set = that bean name, and naming a missing bean fails startup. An application that contributes
its own `Driver` names the bean (`gs.Provide(...).Name("hook")`) and sets `default-driver` once
— or `driver` on the individual instances built through it.

**⚠ `life-window` is not a read-side TTL.** It marks an entry stale; it does not hide it. `Get`
returns an entry whatever its age, and removal is the cleaner's job — every `clean-window`. With
`clean-window=0` a value therefore outlives its `life-window` indefinitely, until capacity
eviction takes it. `examples/basic/` asserts both halves of this: the same 1s `life-window` under two
cleaner settings, one entry gone and one still served.

**⚠ One TTL for the whole instance.** BigCache expires by the single global `life-window`;
there is no per-entry TTL. Reached through the cache façade, `SetBytes`' `ttlSeconds` argument
is **ignored** on purpose (`bytecache.go`) — the signature is the
shared `cache.ByteCache` contract, and BigCache has nothing to honour it with. Need several TTL
classes → define several named instances.

### 3.1 Beans

| Bean | Type | Name | How to inject |
|------|------|------|---------------|
| client | `*StarterBigCache.Cache` | `<name>` | `autowire:"<name>"` |
| cache abstraction | `*cache.Cache` | `bigcache:<name>` | `autowire:"bigcache:<name>"` |

The `*cache.Cache` bean is lazy: un-injected it never instantiates, so there is no config
switch for it (`starter.go`). At that boundary
`bigcache.ErrEntryNotFound` maps to `cache.ErrMiss`, and `Delete` of an absent key is not an
error (`bytecache.go`).

### 3.2 Extension point

Cache assembly is owned by the `Driver` interface
(`driver.go`):

```go
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config) (*Cache, error)
}
```

Provide your own as a **named container bean** — its constructor may inject config bound from
the properties file at wiring time — and select it on each instance:

```go
gs.Provide(func(c *MyConf) StarterBigCache.Driver { return myDriver{c} }).Name("hook")
```

```properties
spring.bigcache.<name>.driver=hook
```

This is the only way to reach `bigcache.Config` fields the starter does not bind, such as
`OnRemove`. [examples/basic/driver.go](examples/basic/driver.go) registers one such Driver bean, named `hook`
and selected once for the family by `spring.bigcache.default-driver=hook`; it owns the whole
assembly and wires `OnRemove`, which is what lets `examples/basic/` assert the hook actually fires.

A driver **attributes its own construction failures**: the error it returns reaches the
container unwrapped, so it should name the stage and the instance, e.g.
`errutil.Explain(err, "bigcache: create instance %q", name)` — see
[DefaultDriver](driver.go) for the pattern.

---

## 4. Verification & fault drills

### 4.1 Observe the per-operation signals and the statistics gauges

[examples/basic/](examples/basic/)'s `observability.go` imports `starter-actuator` and
`starter-otel`, configured in `examples/basic/conf/app.properties`:

```properties
spring.actuator.addr=127.0.0.1:9370
spring.observability.service-name=bigcache-example
spring.observability.trace.exporter=stdout
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

```bash
cd starter/starter-bigcache/examples/basic && go run .    # or ./check.sh
# generate traffic, then:
curl -s :9370/metrics | grep 'bigcache_'
# bigcache_operation_total{operation="get",status="ok",instance="hot"} counts the calls;
# bigcache_hits{instance="hot"} grows only with stats-enabled=true
```

Reading the signals: the counter carries `operation=<get|set|delete>`,
`status=<ok|error>` and `instance=<name>`. A miss counts as `status="ok"` — hit rate is the
gauges' job, not the status axis'. Gauges are pulled on scrape (no per-call cost) and are
**per process**, not per call. The meter scope is `go-spring.org/starter-bigcache` (`observer.go`).

Note that `bigcache_operation_total` appears only **after** the first
operation of that kind: the gauges are observable (always reported), the counter
is an event (reported once something happened). An empty `grep` right after boot is not a
wiring fault — drive one `Get` first. `examples/basic/observability.go` asserts that
`bigcache_operation_total` is exposed on `/metrics`; the other series can be checked the same way.

### 4.2 Eviction drill (the examples/basic/'s `evict` instance)

With `hard-max-cache-size=1` (1 MB) and `max-entry-size=1024`, writing past the cap evicts the
oldest entries. Observable shape: `bigcache_entries{instance="evict"}` plateaus at capacity
while `bigcache_misses` climbs for the evicted keys. `examples/basic/` asserts it from the cache side:
resident entries below what was written, and the `OnRemove` hook having fired.

### 4.3 Cache-abstraction wiring, and the ignored TTL

```go
_ = s.Cache.Set(ctx, "k", "v", 1)       // through the *cache.Cache façade; 1 = ttlSeconds
var v string
err := s.Cache.Get(ctx, "k", &v)        // JSON-decoded into a pointer
if errors.Is(err, cache.ErrMiss) { /* absent */ }
```

The façade serializes with JSON and reports a miss as `cache.ErrMiss`; the wrapper reports
`bigcache.ErrEntryNotFound`. Note the TTL argument is a whole number of **seconds**
(`ttlSeconds int`), not a `time.Duration`.

To see the ignored TTL: set with `ttlSeconds=1`, sleep past a second, read again — the value is
still there, because expiry follows the instance's `life-window` and nothing else (`bytecache.go`).
This is asserted by `examples/basic/main.go` Feature 5, and
by `bytecache_test.go` at the adapter level.

### 4.4 Startup-failure drill: a refusing meter

The instrument set is built once per process, on the first cache construction. If a custom
`MeterProvider` refuses an instrument, startup fails with the stage named rather than
panicking out of the library:

```
cannot wire bean hot(<registration file:line>): constructor returned error: bigcache: create gauge "bigcache.hits": <sdk error>
```

The raw cache built a moment earlier is closed on the way out, so a failed construction never
leaves the eviction goroutine behind (`driver.go`). Note this is
the *only* way `NewCache` fails — the raw cache is already open and healthy when it is called.

### 4.5 Per-call signals: span, counter, access log

Every `Get`/`Set`/`Delete` emits three signals from its observe step (§2.3):
a span named after the operation (`get`/`set`/`delete`, attributes `bigcache.instance`,
`bigcache.operation`, `status`), the `bigcache.operation.total` counter and one access-log line
under tag `_app_bigcache_access` (Warn on failure, Info on success; fields `instance`,
`operation`, `status`, `duration_ms`, and `error` on failure). A miss records `status="ok"` — the
cache answered. The key is not recorded on any of them. Spans ride the span-attribute carrier, so
attributes a layer above attaches still land on them.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup fails: `bigcache: create instance "<name>": ...` | The raw cache could not be built — most often `shards` not a power of two | Fix the value for that instance. |
| Startup fails: `bigcache: create gauge "<metric>": ...` | A custom `MeterProvider` refused an instrument (process-wide) | Check the OTel setup; the named instrument is the one refused. |
| Gauges all zero while `Len()` works | `stats-enabled` was set to `false` | Turn it back on for instances you watch. |
| Gauges vanished after a shutdown/restart cycle | The observer's `PreStop` unregistered every cache's gauges when shutdown began | Expected — a registration lives until shutdown begins, not until the cache closes. |
| `Close()` called twice | `Close()` is idempotent: teardown runs once and repeated calls return the first result | Nothing to do; it is the container's destroy path too. |
| Values truncated / realloc churn | `max-entry-size` under-guessed | It is a pre-allocation hint — size it to real entries. |
| Entries disappear early | `hard-max-cache-size` cap evicting the oldest | Raise or remove the cap. |
| A value past its `life-window` is still returned | `life-window` does not hide entries, and nothing removed it — with `clean-window=0` nothing ever does | Set a non-zero `clean-window`, or treat the instance as having no read-side TTL. |
| Stale values served past the TTL you passed to `Set` | `life-window` is per instance; a per-call TTL is ignored | Size by `life-window`, or use separate instances. |
| No per-call line in the log | The line is under tag `_app_bigcache_access` (successes at Info, failures at Warn); a log level above Info hides successful calls | Look for that tag or lower the level. |
| Two replicas disagree | Entries are process-local heap; nothing is invalidated across replicas | Expected — use a networked backend for coherence. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 7 optional instance keys + 1 optional driver key |
| Required | 0 |
| Quickstart external deps | 0 |
| "Watch out" entries | 4 |

One deliberate deviation from the component's defaults: `stats-enabled` ships **on**, where
bigcache's own `DefaultConfig` leaves it off. §3 gives the reason — without it the starter's
headline gauges are silent zeros, and a default that blanks your own metrics is worse than one
that spends a per-key map. Turn it off where that bookkeeping outweighs the counters.

Design suspects (audit ledger):

- The cache façade's `ttlSeconds` parameter is accepted and discarded
  (`bytecache.go`); the shared interface cannot express BigCache's
  instance-wide TTL. It is now stated in three places (the adapter, the README, §3/§5 here) —
  the risk is not that a reader misses it, but that the three drift apart.

Removed: the per-instance `health` switch and its constant-UP indicator — an in-process heap
cache has no reachability to probe, so the indicator could never fail, and a constant-UP term
in an AND-aggregated readiness carries no signal. bigcache is the recorded exception to the
"health on by default" rule for client starters; it contributes no `health.Indicator` and no
`ping` probe.
