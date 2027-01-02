# starter-ants Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `driver.go`) plus the shared contract in `cloud/gopool`
and the runnable [examples/basic/](examples/basic/) (`examples/basic/check.sh` — self-asserting, no external
dependencies). **ants' own semantics (worker pool, purge, overload) are in
[ants docs](https://github.com/panjf2000/ants)** — everything below is go-spring's increment:
wiring, panic policy, OTel metrics, and graceful shutdown.

**Activation**: any `spring.ants.<name>` entry. The starter registers via
`gs.Module(gs.OnProperty("spring.ants"))` + `conf.BindEach`, creating one named `Pool`
bean per entry. The `spring.ants` prefix names the implementation, so every entry is an
instance and there is no `backend` discriminator. No keys, no pools; there is no `enabled`
switch.

---

## 1. Complete worked project

A service with two isolated pools (small nonblocking I/O pool, larger blocking CPU pool),
and panic reporting through the shared chain. File tree:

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

    "go-spring.org/cloud/gopool"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-ants"
    "go-spring.org/stdlib/goutil"
)

// panics counts task panics reported through the shared goutil chain (§2.4).
var panics atomic.Int64

func init() {
    // Observe the shared chain: pool-task panics are recovered by goutil.Task
    // and reported through goutil.ReportPanic, so every recover site
    // (goroutines, handlers, pool tasks) lands in one stream.
    prev := goutil.OnPanic
    goutil.OnPanic = func(ctx context.Context, info goutil.PanicInfo) {
        panics.Add(1)
        log.Warn(ctx, log.TagAppDef, "recovered panic", log.Any("panic", info.Panic))
        prev(ctx, info)
    }
}

// Service injects pools BY NAME (the map keys under spring.ants).
type Service struct {
    IO  *gopool.Pool `autowire:"io"`
    CPU *gopool.Pool `autowire:"cpu"`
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
            ctx := context.Background()
            var handles []*goutil.Status
            for range 100 {
                h, err := s.CPU.Submit(ctx, func(context.Context) { n.Add(1) }, goutil.DetachCancel)
                if err != nil {
                    log.Error(ctx, log.TagAppDef, err, "submit failed")
                }
                handles = append(handles, h)
            }
            for _, h := range handles {
                h.Wait() // replaces a caller-side WaitGroup
            }
        }()
        return s
    }).As[gs.Rooter]()
}
```

**conf/app.properties** — the complete, commented surface (from the examples/basic/):

```properties
# --- io pool: small, fails fast instead of queueing ------------------------
spring.ants.io.size=2
spring.ants.io.nonblocking=true

# --- cpu pool: bounded blocking pool with idle-worker reclaim --------------
spring.ants.cpu.size=8
spring.ants.cpu.expiry-duration=10s

# --- optional knobs (defaults shown; see §3) -------------------------------
# spring.ants.cpu.driver=<bean-name>
# spring.ants.cpu.max-blocking-tasks=0
# spring.ants.cpu.pre-alloc=false
# spring.ants.cpu.disable-purge=false
```

**Verify** (isomorphic to `examples/basic/check.sh`):

```bash
cd demo && go run .                       # watch for "init ants pool success"
grep -c "recovered panic" <log>           # after submitting a panicking task
```

The examples/basic/ asserts programmatically: 100/100 tasks ran, `IO.Stats().Cap==2`, `CPU.Stats().Cap==8`,
the third submit to a full nonblocking pool returns `gopool.ErrPoolOverload`, the panic
handler fired.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-ants
  └─ init():
       starter.Component("ants", ...)
       gs.Provide(gopool.NewOTelObserver).Name("ants.observer").
          As[gopool.Observer]().As[gs.PreStopper]().
          Condition(gs.OnMissingBean[gopool.Observer]())
       // optional custom metrics observer: gs.Provide(NewMyObserver) (replaces default OTel)
gs.Run()
  ├─ gs.Module(gs.OnProperty("spring.ants")) fires (prefix check: any spring.ants.* key)
  ├─ conf.BindEach("${spring.ants}") → one Config per entry (runs expr + Config.Validate)
  │     (the prefix names the implementation; every entry is an instance)
  ├─ per name: r.Provide(ctor).Name(name).Destroy(release)
  │     ctor wires ①bundled DefaultDriver bean, registered unconditionally —
  │               the entry's `driver` key selects it or a company bean by name:
  │               spring.ants.<name>.driver = <bean-name> (default "" = the single
  │               Driver bean, an ambiguity error once the app registers its own;
  │               naming a missing bean fails startup)
  │               ②Observer — default NewOTelObserver (or user override)
  ├─ bean init: createPool → Driver bean (the bundled DefaultDriver unless `driver` names
  │     another).CreatePool → *gopool.Pool
  │     (ants.NewPool with WithLogger(antsLogger) behind the ants Terminal; NewPool
  │     registers the stats gauges); createPool does not wrap the pool
  ├─ readiness: pools usable from Init/Run hooks
  └─ on shutdown: the observer's PreStop unregisters every pool's OTel gauge
        callback when shutdown begins; the Destroy hook calls Release() → stops
        the purge goroutine and reclaims workers; queued tasks are dropped
```

Design note: the starter uses `gs.Module` so the pool's bean name
is available to pass to the Driver.

Driver contract: `Driver.CreatePool(ctx, name, Config, Observer) (*gopool.Pool, error)`
always returns the family type. The family owns the submit path — task wrapping, metrics,
stats registration — over a `gopool.Terminal`; the ants Terminal
([`driver.go`](driver.go)) only enqueues and translates ants' native errors. A custom
Driver decides the backend: it builds on `DefaultDriver` with the configuration it wants,
or supplies a Terminal of its own through `gopool.NewPool`.

### 2.2 One Submit, layer by layer

`s.CPU.Submit(ctx, task, mode) (*goutil.Status, error)`:

1. `gopool.Pool.Submit` (`cloud/gopool`) builds the task with `goutil.Task` — the
   building block behind `goutil.Go`, which resolves `mode`, installs panic recovery and
   hands back the completion handle — and enqueues the resulting plain closure on the
   `Terminal`. The ants Terminal (`driver.go`) translates ants' native overload / closed
   errors onto `gopool.ErrPoolOverload` / `gopool.ErrPoolClosed`, so callers never
   import the ants package. A rejected task returns a nil handle together with the error.
2. `gopool.Pool.Submit` reports the outcome to `Observer.Submit(ctx, instance, status)`
   (`ok`, `overload`, `closed`, or `error`, where `ctx` is the submitting call's context) — lock-free.
   The per-pool OTel state gauges are registered by `gopool.NewPool` at construction via
   `Observer.ObserveStats` (returns error; a refused registration fails the construction); a nil
   `Observer` means no metrics. The observer unregisters every pool's callback when shutdown begins
   (its `PreStop`).
3. On the worker goroutine: `task(ctx)` runs; a panic is recovered by `goutil.Task` and
   reported through `goutil.OnPanic` before the handle completes (see §2.4).

`Submit` mirrors `goutil.Go` and `SubmitValue` mirrors `goutil.GoValue`: the
context is an argument instead of a closure capture, and `Status.Wait` replaces a
caller-side `WaitGroup`.

### 2.3 Observer — OTel metrics

| Seam | Signature | Registered by | Purpose |
|------|-----------|---------------|---------|
| `Observer` | `Submit(ctx context.Context, instance, status string)` / `ObserveStats(instance string, read func() Stats) error` | Built-in `NewOTelObserver` (bean `ants.observer`, `OnMissingBean[Observer]()`, exported as `Observer` and `gs.PreStopper`) | Export pool metrics. Provide your own `Observer` bean to replace OTel. |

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
its own gauge callback via `meter.RegisterCallback`; the pool does not unregister it, and the
default `otelObserver` unregisters every callback at once from its `PreStop` (when shutdown begins,
before any server stops), so a pool being torn down is never reported or pinned in memory. A later
registration under the same instance replaces the previous callback.

### 2.4 Panic & log bridging

- Panic recovery lives in `goutil.Task`, the same wrapper `goutil.Go` uses: a panicking task
  is recovered on the worker and reported through `goutil.OnPanic` — the same chain
  goroutine/handler/job panics use (the structured-log bridge `go-spring.org/log`
  installs) — before `Status.Wait` returns. No ants panic handler is installed, because
  the panic never reaches ants.
- `DefaultDriver.CreatePool` installs `ants.WithLogger(antsLogger{})`: forwards ants'
  internal logger output to `go-spring.org/log` instead of stdlib `log`.

A process needing custom panic handling wraps `goutil.OnPanic`.

### 2.5 Shutdown

When shutdown begins, the observer's `PreStop` first unregisters every pool's gauge callback at
once; the Destroy hook then calls `pool.Release()`, which stops the background purge goroutine and
closes the pool immediately (`gopool.Pool.Release` calls only `terminal.Release`; it does not
unregister gauges). Tasks still queued are dropped by ants — drain business work in your own Stop
hooks before returning. The pool offers no shutdown wait: a bounded wait (`release-timeout`) does
not exist, because its timeout error was unactionable at destroy time.

---

## 3. Per-key behavior reference

Prefix `spring.ants.<name>.*` — multi-instance, every entry is an instance and its keys
bind directly via `conf.BindEach` (no `backend` discriminator).

| Key | Type | Default | Validation | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|------------|-------------------------|------------------------------|
| `driver` | string | `""` | — | Names the `Driver` bean that assembles the pool. Empty inherits `spring.ants.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Naming a missing bean → startup error. |
| `spring.ants.default-driver` | string | `""` | — | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `size` | int | `256` | `> 0` when `pre-alloc=true` | Max concurrent workers; `<= 0` = unbounded (`Stats().Cap` / `Stats().Free` return `-1`). | Too small + `nonblocking=false` → submitters block; too large → no backpressure. |
| `expiry-duration` | duration | `1s` | `>= 0` | Idle-worker reclaim interval for ants' periodic purger (`0` uses ants' 1s default). ⚠ Ignored when `disable-purge=true`. | Negative → bind error. Very low → worker churn; very high → idle goroutines linger. |
| `pre-alloc` | bool | `false` | requires `size > 0` | Pre-allocates worker-queue memory. | `pre-alloc=true` with `size <= 0` → bind error (`Config.Validate`). |
| `max-blocking-tasks` | int | `0` | `>= 0` (`expr`) | Cap on submitters blocked waiting for a free worker; `0` = unlimited. ⚠ Ignored when `nonblocking=true`. | Negative → bind error. `0` + tiny pool + blocking mode → unbounded submitter pileup. |
| `nonblocking` | bool | `false` | — | `Submit` returns `gopool.ErrPoolOverload` immediately instead of blocking when full. ⚠ Overrides `max-blocking-tasks`. | True without checking `Submit`'s error → silently dropped tasks. |
| `disable-purge` | bool | `false` | — | Keeps workers forever; no purge goroutine. ⚠ Makes `expiry-duration` dead. | Bursty pools retain peak goroutine count. |

Reconciled against `schema.json` and `config.go` — exactly these 7 keys.

---

## 4. Verification & fault drills

### 4.1 Unit tests & examples/basic/ smoke

```bash
go test -race -v ./starter/starter-ants/...
go test -race -v ./starter/starter-ants/examples/basic/...
cd starter/starter-ants/examples/basic && ./check.sh
# expects: "Nonblocking pool correctly rejected submit",
#          "Panic handler fired: 1 times", "== OK ==", exit 0
```

### 4.2 Overload behavior drill

With `io.size=2` + `io.nonblocking=true`: submit two tasks that block on a channel, then a
third — `Submit` returns `gopool.ErrPoolOverload` and increments
`ants.submit.total{instance="io",status="overload"}`.

### 4.3 Panic drill

Submit `func(){ panic("boom") }` on any `DefaultDriver` pool: the process stays up; the
panic surfaces through `goutil.ReportPanic` (structured log).

### 4.4 Metrics drill

With `starter-otel` (or any global `otel.MeterProvider`) configured, scrape the meter to
observe `ants.submit.total` and `ants.pool.{cap,running,free,waiting}` labelled by
`instance`. To substitute a custom metrics sink, provide a bean of type `gopool.Observer`.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| No pool beans; autowire `Pool` fails | No `spring.ants.*` entries | Add at least one `spring.ants.<name>.*` entry — any entry activates the starter. |
| Autowire `gopool.Pool` or `*ants.Pool` fails | `gopool.Pool` is a struct, not an interface; the ants pool is not a bean | Autowire `*gopool.Pool` (the registered bean type). |
| Custom `Driver` bean never used | The entry did not select it (with another `Driver` bean present, an empty `driver` key fails startup as ambiguous) | Name the bean and select it per pool: `spring.ants.<name>.driver = <bean-name>`. |
| Bind fails with `pre-alloc requires size > 0` | `pre-alloc=true` combined with `size <= 0` | Set a positive `size` or set `pre-alloc=false`. |
| Tasks silently dropped | `nonblocking=true` + unchecked `Submit` error | Check `Submit`'s error (`errors.Is(err, gopool.ErrPoolOverload)`). |
| Submitters hang | Blocking pool at capacity, `max-blocking-tasks=0` | Raise `size`, set `max-blocking-tasks`, or enable `nonblocking=true`. |
| Pool panics unobserved by custom logic | Default chain only reports via `goutil.OnPanic` | Install a `goutil.OnPanic` wrapper or contribute a custom `Driver` bean. |
| High goroutine count on idle | `disable-purge=true` or huge `expiry-duration` | Re-enable purge / lower `expiry-duration`. |
| Panic reported twice | A `goutil.OnPanic` override chains to `prev` more than once | Wrap-and-forward (`prev(ctx, info)`) at most once. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 7 |
| Required | 0 |
| Quickstart external deps | 0 |
| Unit tests | `config_test.go`, `driver_default_test.go`, `driver_test.go`, `starter_test.go` |

Design notes:

1. Metrics use the standard `Observer` seam (default `NewOTelObserver` under
   `OnMissingBean[Observer]()`, bean `ants.observer` exported as `Observer` and `gs.PreStopper`):
   a lock-free submit counter on the hot path plus one OTel observable gauge callback per pool,
   unregistered together by the observer's `PreStop` when shutdown begins.
2. Per-pool driver selection is supported via `Config.Driver` (`${driver:=}`); the family-level
   selection key is `spring.ants.default-driver`.
3. Panics flow into the shared `goutil.OnPanic` chain; custom handling wraps `goutil.OnPanic`.
4. The provider observer parameter uses `gs.TagArg("?")`: explicitly supplying nil disables metrics
   observation for that pool.
