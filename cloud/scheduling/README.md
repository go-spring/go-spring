# scheduling

[English](README.md) | [中文](README_CN.md)

`scheduling` runs periodic and cron-scheduled background jobs — the Go-idiomatic
equivalent of Spring's `@Scheduled` / `TaskScheduler`. A `Job` (built by
`NewJob`) bundles a run function, a `Trigger` and the execution options; a
`Scheduler` drives it with graceful-shutdown drain. Inside a Go-Spring
application, importing the package registers the `gs.Server` that drives every
`*Job` bean (see [IoC container](#ioc-container)).

The scheduler is single-process by design. On a multi-replica deployment
`WithLock` de-duplicates fires (only the lock holder runs) — it adds no
sharding, failover, or task orchestration. For those, use an external job
platform instead (e.g. `starter-xxljob`); reach for `scheduling` when the
job is in-process work (cache refresh, heartbeats, cleanup) that does not
justify operating a scheduler center.

## How it works

The obvious way to run something on a timer is a loop:

```go
for {
    doWork()
    time.Sleep(10 * time.Second)
}
```

This works until it doesn't: the real gap is 10s *plus* however long `doWork`
took, so the schedule slips each round; "every day at 03:00" cannot be written
this way at all (a sleep is a duration, not a time of day); and a task asleep
in `time.Sleep` cannot be woken for shutdown.

`scheduling` splits the question in two. A `Trigger` answers only *"when is the
next fire?"* — it does no waiting and keeps no state. The waiting is a loop per
task inside the `Scheduler`, and each turn does four things:

1. Ask the trigger for the next instant, passing the current `Now` and the
   `LastScheduled` it returned last time.
2. Arm a timer for that instant; wait on the timer *and* the shutdown signal.
3. When the timer fires, dispatch the run (inline, for fixed-delay).
4. Record the instant just scheduled as `LastScheduled`, then go to 1.

Drift dies in step 4: the trigger is fed the instant it *planned*, so
`FixedRate(d)` always schedules `last planned + d` — fire k lands on
`first fire + k*d`, error never compounds. When a slow run pushes past whole
intervals, the trigger jumps to the next slot on the *original* grid and drops
the missed ones in bulk — the phase is unchanged. (`FixedDelay` is the
deliberate exception: it anchors on completion, for work that must never
overlap.)

The split buys the rest too: cron is expressible at all (a time of day needs an
instant), shutdown is immediate (a waiting task wakes on the signal), and
overlap is an explicit `ConcurrencyPolicy` rather than whatever the loop
happens to do.

### How the wait works, and how precise it is

The wait is one one-shot `time.NewTimer(time.Until(next))` per turn — sleep
*until an instant*, not *for a duration* — no poll, no timing wheel, no tick
rate. Cost scales with the number of **tasks**, not fires: one in-flight timer
plus one parked loop goroutine per task, all in the runtime's shared timer
heap. At job-scale counts (tens to hundreds) it is negligible.

Precision is the Go runtime's: never *before* the planned instant, then within
a millisecond-scale wake-up delay (sensitive to `GOMAXPROCS` and load). That
lag is not drift — the next fire is still measured from the planned instant —
and it is exported as the `scheduling.lag` histogram. Cron is coarser by
construction: no seconds field, so a cron fire aligns to the minute at best.

### The runtime model

After `Start`, each task owns one *loop* goroutine that asks the trigger, waits,
and dispatches. A fire runs **inline** in the loop (fixed-delay — hence serial)
or in a dispatched *run* goroutine (fixed-rate / cron), bounded by the policy:

| Policy | In-flight runs | A fire while one runs |
| --- | --- | --- |
| `Skip` (default) | ≤ 1 | dropped (`skipped_policy`) |
| `Queue` | ≤ 1 running + 1 parked | first parks, the rest dropped |
| `Replace` | ≤ 1 (the newest) | cancels the in-flight run, starts the new one |

Contexts form one tree rooted at the `Start` ctx: loop ctx per task (cancelled
by the task's cancel func), run ctx per fire (plus `WithTimeout` / `Replace`
cancellation) — cancel the root and everything stops. Two mutexes, never
nested: the scheduler's for the registry and lifecycle, each task's for its
timing state, so managing tasks never contends with running them.

Lifecycle: `Schedule` works before or after `Start`; its cancel func removes
that one task. `Stop` is terminal — cancels the root, drains every loop and
run bounded by the caller's ctx, and reports a deadline error on timeout (the
remaining runs finish on their own).

## The API

| API | What it does |
| --- | --- |
| `NewScheduler()` | Creates a scheduler; nothing runs until `Start`. Every fire is reported through the package's built-in metrics and logs (see below). |
| `NewJob(name, trigger, run, opts...)` | Builds a `Job`: the registration bundle of name, run function, trigger, execution options, and (via `.WithLock`) the distributed lock. Panics on an empty name, nil run or nil trigger (programming errors, like the trigger constructors). |
| `Schedule(job)` | Registers a `Job` (before or after `Start`); returns a cancel that stops and removes it. Rejects a duplicate name or a stopped scheduler. |
| `FixedRate(d, opts...)` | Fire every d, anchored on the last **scheduled** time so drift does not accumulate. |
| `FixedDelay(d, opts...)` | Fire d after the previous run **completes**; never overlaps, no concurrency policy applies. |
| `After(d)` | Fire exactly once, d after the schedule starts, then stop the job — deferred one-shot work. |
| `WithInitialDelay(d)` | Trigger option for `FixedRate`/`FixedDelay`: delay the first fire by d; later fires follow the normal cadence. |
| `WithJitter(d)` | Trigger option for `FixedRate`/`FixedDelay`: delay each fire by a random [0, d) so shared cadences don't stampede a downstream. The delay feeds the next anchor, so the average interval becomes d + jitter/2. |
| `DailyWindow(start, end, tr)` | Fire tr's schedule only inside the daily window [start, end); fires outside it move to the next window's start. |
| `ParseCron(expr)` | Standard 5-field cron; returns `(Trigger, error)`. `*`, ranges `a-b`, steps `*/n`, lists; the classic day-of-month / day-of-week OR rule. |
| `WithConcurrencyPolicy(p)` | `Skip` (default, K8s "Forbid"), `Queue` (one may wait), `Replace` (cancel in-flight, K8s "Replace") — for fixed-rate/cron overlaps. |
| `WithTimeout(d)` | Cancels the job's context after the deadline, per run. |
| `WithLock(l, key, ttl)` | Multi-replica de-duplication: a fire only runs when the lock is taken. Takes the `cloud/lock.Locker` directly — the type the lock backends and starter-lock-* beans already are. |
| `Start(ctx)` / `Stop(ctx)` | Lifecycle. `Stop` cancels, waits for every loop and in-flight run; if the caller's ctx ends first it returns `ctx.Err()` while runs finish on their own. A stopped scheduler cannot be restarted — build a new one. |

## Usage

### 1. Schedule a job

```go
sch := scheduling.NewScheduler()

job := scheduling.NewJob("heartbeat", scheduling.FixedRate(10*time.Second),
    func(ctx context.Context) error {
        log.Println("tick")
        return nil
    },
    scheduling.WithTimeout(3*time.Second),
)
if _, err := sch.Schedule(job); err != nil {
    log.Fatal(err)
}

ctx, cancel := context.WithCancel(context.Background())
_ = sch.Start(ctx)
defer func() { cancel(); _ = sch.Stop(context.Background()) }()
```

### 2. Pick the right trigger

- `FixedRate` — steady cadence regardless of run duration (may overlap; see the
  concurrency policy).
- `FixedDelay` — spacing measured from completion; inherently serial.
- `After` — a single delayed fire ("do this once, a bit later").
- `DailyWindow` — wrap any of the above to fire only within, say, 9:00–18:00.
- `ParseCron("*/5 * * * *")` — wall-clock schedule; evaluated in the location of the
  reference time. No seconds field — sub-minute granularity is what
  `FixedRate`/`FixedDelay` are for.

Both fixed triggers take `WithInitialDelay(d)` when the first fire should wait
for a warm-up instead of one interval, and `WithJitter(d)` when many jobs share
a cadence and must not fire in lockstep.

### 3. Overlapping fires

A fixed-rate/cron job due to fire while its previous run is still executing:

- `Skip` (default): drop the new fire.
- `Queue`: let one fire wait; further ones are dropped.
- `Replace`: cancel the in-flight run's context and start the new one.

### 4. Observing what happened

Observability is built in: every fire reports `scheduling.runs{job,status}`
plus, for runs, `scheduling.run.duration{job,status}` and `scheduling.lag{job}`,
and one log line carrying the same `job`/`status` keys. The statuses are
exclusive — `ok | error | panic | skipped_policy | skipped_lock` — so the sum
over the dimension is the number of fires. A lock held by another replica is
`skipped_lock` with no error; a real locker backend failure is also
`skipped_lock` but its log line carries the error. Runs additionally open a
span on the global otel pipeline (`scheduler.job <name>`); a swallowed fire has
no run to trace.

## IoC container

Importing the package in a Go-Spring application registers a `gs.Server` that
opens no port: it collects every `*Job` bean and drives it — jobs start firing
once the application is ready and, on `SIGTERM`, in-flight runs drain before
the process exits, bounded by the orchestrator's kill deadline rather than a
config value. The only configuration key is `spring.scheduler.enabled`
(`true` by default). The server is active only once at least one `Job` bean
exists, so importing the package without jobs costs nothing.

A job is a bean of exactly the concrete type `*Job` — no interface, no
`.As[T]()`, no `.Name` on the Provide (the job's identity — task name, default
lock key, metric label — is the name inside `NewJob`; a bean name would be a
second, unused name for the same thing). Build it with `NewJob` in the work's
constructor, typically from a bound method of your own struct so the job's
dependencies are resolved by the container:

```go
func NewCleanupJob(db *gormcore.DB) *scheduling.Job {
    svc := &CleanupService{db: db}
    return scheduling.NewJob("cleanup", scheduling.FixedRate(5*time.Minute), svc.Cleanup)
}

func main() {
    gs.Provide(NewCleanupJob)
    gs.Run()
}
```

`NewJob` panics on an empty name, a nil run function or a nil trigger, and the
trigger constructors panic on a non-positive duration or a nil trigger; a bad
cron returns an error from `ParseCron`. All of this happens during wiring, so a
programming mistake surfaces at boot rather than as a job that silently never
fires. A duplicate job name is the one thing a job
cannot know about itself; `Server.Run` checks it before signalling readiness.

For multi-replica de-duplication, inject a `lock.Locker` bean (from
`starter-lock-{redis,etcd,consul}`) into the job's constructor and pass it
straight to `WithLock`. Each fire acquires the lock and the loser skips that
fire: strict max-concurrency = 1, not "one replica owns the job" — a replica
that lost one fire can win the next.

The schedule lives in code, deliberately — there are no per-job schedule keys.
A job's cadence is part of what the job *is*; a retunable cadence is an ops
knob, which is what a job platform (`starter-xxljob`) is for.

`examples/basic/` is a runnable demo of fixed-rate, fixed-delay, cron and a
lock-guarded job plus a struct job with injected config (backed by an in-process
`MemoryLocker`, so no docker is required for the default profile).

## Rules the package guarantees

- A panicking job cannot kill the loop: the panic becomes an error reported via
  the fire's instrumentation, wrapped in `ErrJobPanicked` so `errors.Is` tells it apart from a
  run that merely returned an error.
- `Stop` drains deterministically: loops return, in-flight runs complete, only
  then is the scheduler stopped.
- Fail-fast on programming errors: `NewJob` panics on an empty name, nil run or
  nil trigger; `FixedRate`/`FixedDelay`/`After`/`WithInitialDelay`/`WithJitter`
  panic on non-positive durations; `DailyWindow` panics on a nil trigger or a
  window outside one day; `ParseCron` returns an error on a malformed expression.
  `Schedule` rejects duplicate names.
- Each process's scheduler is independent — this is not a distributed scheduler;
  replica coordination is what the `WithLock` layer adds.

## Design notes

- `cloud/scheduling` deliberately hooks no service governance: no
  `ExecutorFor` seam and no resource label (the governance README's §6
  label table excludes it on purpose). Rate limiting is meaningless (the
  cadence is self-controlled), retry is harmful (a side-effecting task would
  run twice in a short window), a circuit breaker is a net negative (open =
  the job silently stops running), timeout already exists as the local
  `WithTimeout`, and endpoint selection does not apply. What needs governing is
  a call the job body makes (say an http-client `http:` label), not the job
  itself; job health is covered by the `scheduling.runs` outcome plus the lag
  metric. The full rationale lives in `cloud/governance/README.md`.
- `NewScheduler` returns the exported concrete `*Scheduler` (all fields
  private) — the `Scheduler` interface was removed. `NewJob` returns `*Job` and
  panics on invalid programmer input (like the trigger constructors; `ParseCron`
  stays error-returning), and `Schedule(j *Job)` is the one registration form;
  the `Job` interface was removed. The criterion is "an
  abstraction layer is only warranted when multiple components are
  interchangeable" — do not add an interface to a single implementation.
- A job bean starts under the pointer condition `gs.OnBean[*Job]()`. A value
  condition on `Job` never matches (already tripped over); `AsJob` / `Runnable`
  are gone (a method value is already a func), and nothing needs `.As[T]()`.
- `WithLock(l lock.Locker, key string, ttl time.Duration)` goes through the
  same option entry as `WithTimeout` / `WithConcurrencyPolicy` (a `Job` has no
  chained setter). It takes `cloud/lock.Locker` directly — no intermediate
  Locker type, no adapter; the lock bean is injected into the job constructor,
  and the server keeps no Lockers map.
- Observability is built in (`observe.go`: `scheduling.runs{job,status}` /
  `run.duration` / `lag` plus same-key logs and one span per run; per-call
  instruments); `Observer` / `WithObserver` / `Event` were all removed. The
  instrumentation scope is `go-spring.org/cloud/scheduling`.
- `FixedDelay`'s serial execution is auto-derived: `Schedule` does a concrete
  `trigger.(fixedDelay)` type assertion, because seriality is the invariant of
  its "measured from completion" semantics, not a user option. The
  `serialTrigger` marker interface was removed; if "fixedRate/cron + serial" is
  ever needed, add a `WithSerial()` option (`isSerial = opts.Serial ||
  isFixedDelay`). A custom `Trigger` is an exported extension point, but the
  README writes no extension chapter for it (a low-frequency case).
