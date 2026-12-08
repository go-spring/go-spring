# starter-ants Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `driver.go`, `pool.go`, `observer.go`)
and the runnable [example/](example/) (`example/check.sh` — self-asserting, no external
dependencies). **ants' own semantics (worker pool, purge, overload) are in
[ants docs](https://github.com/panjf2000/ants)** — everything below is go-spring's increment:
wiring, task observers, panic policy, OTel metrics, and graceful shutdown.

**Activation**: any `spring.ants.<name>` entry. The starter registers via
`gs.Module(gs.OnProperty("spring.ants"))` + `conf.BindEach`, creating one named `Pool`
bean per entry. The `spring.ants` prefix names the implementation, so every entry is an
instance and there is no `backend` discriminator. No keys, no pools; there is no `enabled`
switch.

---

## 1. Complete worked project

A service with two isolated pools (small nonblocking I/O pool, larger blocking CPU pool),
panic reporting through the shared chain, and a custom `PoolObserver`. File tree:

```
demo/
├── go.mod
├── main.go
├── worker.go
└── conf/
    └── app.properties
```

**go.mod** (module deps that matter):

```
require (
    go-spring.org/spring       v1.3.x
    go-spring.org/starter-ants latest
    go-spring.org/starter-otel latest   // optional: export ants OTel metrics
)
```

**main.go**:

```go
package main

import (
    _ "demo/worker"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-ants"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**worker.go** — the application's entire pool surface:

```go
package worker

import (
    "context"
    "sync/atomic"
    "time"

    "go-spring.org/log"
    "go-spring.org/spring/gs"
    StarterAnts "go-spring.org/starter-ants"
    "go-spring.org/stdlib/goutil"
)

// panics counts task panics reported through the shared goutil chain (§2.4).
var panics atomic.Int64

func init() {
    // Observe the shared chain: pool-task panics are bridged into
    // goutil.ReportPanic by DefaultDriver, so every recover site (goroutines,
    // handlers, pool tasks) lands in one stream.
    prev := goutil.OnPanic
    goutil.OnPanic = func(ctx context.Context, info goutil.PanicInfo) {
        panics.Add(1)
        log.Warn(ctx, log.TagAppDef, "recovered panic", log.Any("panic", info.Panic))
        prev(ctx, info)
    }
}

// Service injects pools BY NAME (the map keys under spring.ants).
type Service struct {
    IO  StarterAnts.Pool `autowire:"io"`
    CPU StarterAnts.Pool `autowire:"cpu"`
}

func init() {
    // gs only wires root-reachable beans: a Provide bean that nothing injects
    // and that exports nothing is never instantiated in prod. Export as
    // gs.Rooter (or inject it somewhere) so the container materializes it.
    gs.Provide(func() *Service {
        s := &Service{}
        // demo workload: 100 counting tasks on the CPU pool
        go func() {
            time.Sleep(500 * time.Millisecond)
            var n atomic.Int64
            for range 100 {
                _ = s.CPU.Submit(func() { n.Add(1) })
            }
        }()
        return s
    }).Export(gs.As[gs.Rooter]())
}
```

**conf/app.properties** — the complete, commented surface (from the example):

```properties
# --- io pool: small, fails fast instead of queueing ------------------------
spring.ants.io.size=2
spring.ants.io.nonblocking=true

# --- cpu pool: bounded blocking pool with idle-worker reclaim --------------
spring.ants.cpu.size=8
spring.ants.cpu.expiry-duration=10s

# --- optional knobs (defaults shown; see §3) -------------------------------
# spring.ants.cpu.driver=?
# spring.ants.cpu.max-blocking-tasks=0
# spring.ants.cpu.pre-alloc=false
# spring.ants.cpu.disable-purge=false
# spring.ants.cpu.release-timeout=0s
```

**Verify** (isomorphic to `example/check.sh`):

```bash
cd demo && go run .                       # watch for "init ants pool success"
grep -c "recovered panic" <log>           # after submitting a panicking task
```

The example asserts programmatically: 100/100 tasks ran, `IO.Cap()==2`, `CPU.Cap()==8`,
the third submit to a full nonblocking pool returns `ants.ErrPoolOverload`, the panic
handler fired, and the custom `PoolObserver` wrapped all 101 CPU tasks.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-ants
  └─ init():
       starter.Component("ants", ...)
       gs.Provide(NewOTelObserver).Condition(gs.OnMissingBean[Observer]())
       // optional custom task observer: gs.Provide(NewX).Export(gs.As[PoolObserver]())
       // optional custom metrics observer: gs.Provide(NewMyObserver) (replaces default OTel)
gs.Run()
  ├─ gs.Module(gs.OnProperty("spring.ants")) fires (prefix check: any spring.ants.* key)
  ├─ conf.BindEach("${spring.ants}") → one Config per entry (runs expr + Config.Validate)
  │     (the prefix names the implementation; every entry is an instance)
  ├─ per name: r.Provide(ctor).Name(name).Destroy(destroyPool).Caller(1)
  │     ctor wires ①optional Driver bean — none → bundled DefaultDriver; several
  │               coexist → the entry selects one by name:
  │               spring.ants.<name>.driver = <bean-name> (default "?" = the single
  │               Driver bean by type; naming a missing bean fails startup)
  │               ②[]PoolObserver collection — container collects every bean exported
  │                  as PoolObserver ("?" allows empty)
  │               ③Observer — default NewOTelObserver (or user override)
  ├─ bean init: createPool → (Driver bean | DefaultDriver).CreatePool
  │     (ants.NewPool with WithLogger(antsLogger) + WithPanicHandler(goutil.ReportPanic))
  │     newObservedPool folds observers into a fixed chain and registers per-pool
  │     OTel state gauges via Observer.ObserveStats
  ├─ readiness: pools usable from Init/Run hooks
  └─ on shutdown: destroyPool → unregisters OTel gauge callback, then calls
        ReleaseTimeout(c.ReleaseTimeout) if > 0, else Release()
```

Design note: the starter uses `gs.Module` instead of `gs.Group` so the pool's bean name
is available to label `PoolObserver.OnSubmit` and `Observer` metrics, and to attach
`Caller(1)`.

### 2.2 One Submit, layer by layer

`s.CPU.Submit(task)`:

1. `observedPool.Submit` (`pool.go`) runs the folded `PoolObserver` chain (if any) around
   `task`, innermost = your task. With zero `PoolObserver` beans, no wrapper closure is
   allocated.
2. `antsPool.Submit` (`driver.go`) hands the task to `*ants.Pool`.
3. `observedPool.Submit` reports the outcome to `Observer.Submit(instance, status)`
   (`ok`, `overload`, `closed`, or `error`) — lock-free.
4. On the worker goroutine: panic → the goutil report bridge (see §2.4).

### 2.3 Observers — task wrapping & OTel metrics

Two distinct extension seams:

| Seam | Signature | Registered by | Purpose |
|------|-----------|---------------|---------|
| `PoolObserver` | `OnSubmit(name string, task func()) func()` | `gs.Provide(NewX).Export(gs.As[PoolObserver]())` (0..N) | Wrap every submitted task (context propagation, duration logging, per-pool rate limiting). |
| `Observer` | `Submit(instance, status string)` / `ObserveStats(instance string, read func() Stats) (off func(), err error)` | Built-in `NewOTelObserver` under `OnMissingBean[Observer]()` (0..1) | Export pool metrics. Provide your own `Observer` bean to replace OTel. |

Built-in OTel instruments (`go-spring.org/starter-ants` meter scope):

| Metric | Type | Unit | Labels | Description |
|--------|------|------|--------|-------------|
| `ants.submit.total` | `Int64Counter` | `{task}` | `instance`, `status` (`ok`/`overload`/`closed`/`error`) | Pool task submissions by outcome. |
| `ants.pool.cap` | `Int64ObservableGauge` | `{worker}` | `instance` | Configured worker capacity (`-1` if unbounded). |
| `ants.pool.running` | `Int64ObservableGauge` | `{worker}` | `instance` | Currently executing workers. |
| `ants.pool.free` | `Int64ObservableGauge` | `{worker}` | `instance` | Idle workers available (`-1` if unbounded). |
| `ants.pool.waiting` | `Int64ObservableGauge` | `{worker}` | `instance` | Tasks blocked waiting for a worker. |

Because ants is purely in-process (no external dependency), it does not route through the
resilience executor chain and emits no per-submit span or access log. Each pool registers
its own gauge callback via `meter.RegisterCallback` and unregisters it on `Release()` /
`ReleaseTimeout()` so destroyed pools are never reported or pinned in memory.

### 2.4 Panic & log bridging

`DefaultDriver.CreatePool` installs:

- `ants.WithPanicHandler`: bridges straight into `goutil.ReportPanic(context.Background(), p)`
  — the same goutil chain goroutine/handler/job panics use (the structured-log bridge
  `go-spring.org/log` installs). ants hands over only the panic value, so `ReportPanic` is
  called from the deferred recover in the worker with panicking frames still on the stack.
- `ants.WithLogger(antsLogger{})`: forwards ants' internal logger output to
  `go-spring.org/log` instead of stdlib `log`.

A process needing custom panic handling contributes its own `Driver` bean with its own
`ants.WithPanicHandler`.

### 2.5 Shutdown

`destroyPool` first unregisters the pool's metrics callback, then:

- When `release-timeout` is `0s` (default): calls `pool.Release()`, stopping the background
  purge goroutine and closing the pool immediately. Tasks still queued are dropped by ants
  — drain business work in your own Stop hooks before returning.
- When `release-timeout` > 0: calls `ReleaseTimeout(c.ReleaseTimeout)`, blocking up to that
  duration for in-flight workers to finish before returning `ants.ErrTimeout` if any remain.

---

## 3. Per-key behavior reference

Prefix `spring.ants.<name>.*` — multi-instance, every entry is an instance and its keys
bind directly via `conf.BindEach` (no `backend` discriminator).

| Key | Type | Default | Validation | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|------------|-------------------------|------------------------------|
| `driver` | string | `?` | — | Names the `Driver` bean that assembles the pool; `?` injects the single Driver bean by type (or falls back to `DefaultDriver`). | Naming a missing bean → startup error. |
| `size` | int | `256` | `> 0` when `pre-alloc=true` | Max concurrent workers; `<= 0` = unbounded (`Cap()` / `Free()` return `-1`). | Too small + `nonblocking=false` → submitters block; too large → no backpressure. |
| `expiry-duration` | duration | `1s` | `>= 0` | Idle-worker reclaim interval for ants' periodic purger (`0` uses ants' 1s default). ⚠ Ignored when `disable-purge=true`. | Negative → bind error. Very low → worker churn; very high → idle goroutines linger. |
| `pre-alloc` | bool | `false` | requires `size > 0` | Pre-allocates worker-queue memory. | `pre-alloc=true` with `size <= 0` → bind error (`Config.Validate`). |
| `max-blocking-tasks` | int | `0` | `>= 0` (`expr`) | Cap on submitters blocked waiting for a free worker; `0` = unlimited. ⚠ Ignored when `nonblocking=true`. | Negative → bind error. `0` + tiny pool + blocking mode → unbounded submitter pileup. |
| `nonblocking` | bool | `false` | — | `Submit` returns `ants.ErrPoolOverload` immediately instead of blocking when full. ⚠ Overrides `max-blocking-tasks`. | True without checking `Submit`'s error → silently dropped tasks. |
| `disable-purge` | bool | `false` | — | Keeps workers forever; no purge goroutine. ⚠ Makes `expiry-duration` dead. | Bursty pools retain peak goroutine count. |
| `release-timeout` | duration | `0s` | `>= 0` | Shutdown wait bound for in-flight workers via `ReleaseTimeout`; `0s` calls `Release` immediately. | Negative → bind error. Too small for slow tasks → `ants.ErrTimeout` on shutdown. |

Reconciled against `schema.json` and `config.go` — exactly these 8 keys.

---

## 4. Verification & fault drills

### 4.1 Unit tests & example smoke

```bash
go test -race -v ./starter/starter-ants/...
go test -race -v ./starter/starter-ants/example/...
cd starter/starter-ants/example && ./check.sh
# expects: "Nonblocking pool correctly rejected submit",
#          "Panic handler fired: 1 times",
#          "PoolObserver observed CPU tasks: 101", "== OK ==", exit 0
```

### 4.2 Overload behavior drill

With `io.size=2` + `io.nonblocking=true`: submit two tasks that block on a channel, then a
third — `Submit` returns `ants.ErrPoolOverload` and increments
`ants.submit.total{instance="io",status="overload"}`.

### 4.3 Panic drill

Submit `func(){ panic("boom") }` on any `DefaultDriver` pool: the process stays up; the
panic surfaces through `goutil.ReportPanic` (structured log).

### 4.4 Metrics drill

With `starter-otel` (or any global `otel.MeterProvider`) configured, scrape the meter to
observe `ants.submit.total` and `ants.pool.{cap,running,free,waiting}` labelled by
`instance`. To substitute a custom backend, provide a bean of type `StarterAnts.Observer`.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| No pool beans; autowire `Pool` fails | No `spring.ants.*` entries | Add at least one `spring.ants.<name>.*` entry — any entry activates the starter. |
| Autowire `*ants.Pool` fails | Injected concrete `*ants.Pool` instead of `StarterAnts.Pool` | Autowire `StarterAnts.Pool` (interface), not `*ants.Pool`. |
| Custom `Driver` bean never used | Multiple `Driver` beans exist or entry did not select it | Select per pool with `spring.ants.<name>.driver = <bean-name>` (default `"?"` injects the sole Driver bean by type). |
| Bind fails with `pre-alloc requires size > 0` | `pre-alloc=true` combined with `size <= 0` | Set a positive `size` or set `pre-alloc=false`. |
| Tasks silently dropped | `nonblocking=true` + unchecked `Submit` error | Check `Submit`'s error (`errors.Is(err, ants.ErrPoolOverload)`). |
| Submitters hang | Blocking pool at capacity, `max-blocking-tasks=0` | Raise `size`, set `max-blocking-tasks`, or enable `nonblocking=true`. |
| Pool panics unobserved by custom logic | Default chain only reports via `goutil.OnPanic` | Install a `goutil.OnPanic` wrapper or contribute a custom `Driver` bean. |
| Custom `PoolObserver` ignored | Bean not exported as `PoolObserver` | `gs.Provide(NewX).Export(gs.As[StarterAnts.PoolObserver]())`. |
| High goroutine count on idle | `disable-purge=true` or huge `expiry-duration` | Re-enable purge / lower `expiry-duration`. |
| Panic reported twice | A `goutil.OnPanic` override chains to `prev` more than once | Wrap-and-forward (`prev(ctx, info)`) at most once. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 8 |
| Required | 0 |
| Quickstart external deps | 0 |
| Unit tests | `config_test.go`, `driver_test.go`, `observer_test.go`, `starter_test.go` |

Resolved historical suspects:

1. ~~(fixed)~~ `MetricsObserver.Snapshot()` returned half-empty stats requiring manual
   `Enrich` and took an `RLock` on every `Submit` — replaced with the standard `Observer`
   seam (`NewOTelObserver` under `OnMissingBean[Observer]()`) aligned with
   `starter-bigcache`: lock-free submit counter + per-pool observable gauges unregistered
   on destroy.
2. ~~(fixed)~~ per-pool driver selection — supported via `Config.Driver` (`${driver:=?}`).
3. ~~(fixed)~~ package-level `SetPanicHandler` global — removed; panics bridge into
   `goutil.ReportPanic`, custom handling goes through a `Driver` bean.
4. ~~(fixed)~~ package-level `RegisterObserver` global — replaced with container-collected
   `[]PoolObserver` folded at pool build time (zero wrapper overhead when empty).
