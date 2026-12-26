# batch

[English](README.md) | [中文](README_CN.md)

`batch` is a zero-dependency abstraction for batch processing and short-lived
tasks — the Go-idiomatic equivalent of Spring Batch and Spring Cloud Task —
together with its Go-Spring runner. A [`Job`](job.go) is an ordered list of
[`Step`](job.go)s; a [`ChunkStep`](chunk.go) reads/processes/writes items in
restartable chunks; a [`JobRepository`](repository.go) persists progress so a
crashed run resumes from the last committed chunk.

Inside a Go-Spring application, importing this package registers the default
[`Observer`](observe.go) and — once the application registers at least one
[`JobDefinition`](definition.go) bean — the runner that launches
`run-on-startup` jobs when the app is ready, drains them on shutdown, and
exports a [`*Launcher`](launcher.go) bean for on-demand runs. The runner opens
no network port; a durable backend is a separate starter that contributes a
[`JobRepository`](repository.go) bean (see `starter-batch-redis`).

## Features

- Typed generic `Reader[T]` / `Processor[I,O]` / `Writer[T]` — plain interfaces,
  no XML, no annotations.
- `ChunkStep[I, O]` — reads a chunk, processes it, writes it, commits progress;
  a committed chunk is never re-read on restart.
- `Func(name, fn)` — wraps a one-shot function as a single-step Cloud Task job.
- `JobRepository` seam with an in-process `NewMemoryRepository()` for tests;
  durable backends contribute a bean (see `starter-batch-redis`).
- Optional `Checkpointer` on a reader to persist its resume position; optional
  `Closer` on reader/writer for resource cleanup.
- Optional resilience: set `ChunkStep.Retry` or plug in a `chain.Executor`
  to wrap each chunk with retry / circuit-breaker.
- Go-Spring runner: `Provide` / `JobDefinition`, `*Launcher`, `spring.batch.*`
  config, `run-on-startup` (Cloud Task) or scheduled launches, and graceful
  drain.

## Usage (engine only)

```go
package main

import (
    "context"
    "fmt"

    "go-spring.org/cloud/experimental/batch"
)

func main() {
    items := []int{1, 2, 3, 4, 5}
    i := 0

    step := &batch.ChunkStep[int, int]{
        Name:      "double",
        ChunkSize: 2,
        Reader: batch.ReaderFunc[int](func(ctx context.Context) (int, bool, error) {
            if i >= len(items) {
                return 0, false, nil
            }
            v := items[i]
            i++
            return v, true, nil
        }),
        Processor: batch.ProcessorFunc[int, int](func(_ context.Context, v int) (int, bool, error) {
            return v * 2, true, nil
        }),
        Writer: batch.WriterFunc[int](func(_ context.Context, out []int) error {
            fmt.Println("wrote:", out)
            return nil
        }),
    }

    job := &batch.Job{Name: "doubler", Steps: []batch.Step{step}}
    _, _ = job.Run(context.Background(), batch.NewMemoryRepository(), batch.Params{"date": "2026-07-19"})
}
```

## Runner (Go-Spring integration)

Import `go-spring.org/cloud/experimental/batch`, register a `JobDefinition` per
job, and either flip `run-on-startup=true` (Cloud Task) or trigger the job
through the exported `*Launcher` bean from another bean (e.g. a
`cloud/scheduling` job).

### Register a job

`batch.Provide` names the bean after the job and exports it as `JobDefinition`,
so the runner collects it and matches it to its config entry by name.

```go
import (
    "go-spring.org/cloud/experimental/batch"
)

var reportStep = batch.Func("generate", func(ctx context.Context) error {
    return svc.GenerateReport(ctx)
})

func main() {
    // Cloud Task: a one-shot function wrapped as a single-step job.
    batch.Provide("report", reportStep)

    // Chunk job: multiple typed steps composed into one job.
    batch.Provide("reconcile", &batch.ChunkStep[Row, Row]{
        Name:      "load",
        Reader:    &csvReader{path: "/data/txn.csv"},
        Writer:    &sqlWriter{db: db},
        ChunkSize: 500,
    })

    gs.Run()
}
```

### Declare which jobs run on startup

```properties
# Fire "report" once when the application is ready (Cloud Task).
spring.batch.jobs.report.run-on-startup=true
spring.batch.jobs.report.params.date=2026-07-19

# "reconcile" has no entry: it is launched on demand by another bean
# (a scheduling.Job, an HTTP handler) via the *Launcher bean.
```

A configured job with no matching `JobDefinition` bean is a **fail-fast startup
error**, so a typo surfaces at boot rather than as a job that silently never
fires.

### Two shapes: Cloud Task vs. scheduled batch

| Shape        | How it fires                                                            | Config                                                     |
|--------------|------------------------------------------------------------------------|------------------------------------------------------------|
| Cloud Task   | Once when the application becomes ready.                                | `spring.batch.jobs.<name>.run-on-startup=true`             |
| Scheduled    | On every fire of a `cloud/scheduling` trigger (cron / fixed-rate / fixed-delay). | a `*scheduling.Job` bean that injects `*Launcher` |

```go
import (
    "go-spring.org/cloud/experimental/batch"
    "go-spring.org/cloud/scheduling"
)

type NightlyReconcile struct {
    Launcher *batch.Launcher `autowire:""`
}

func NewNightlyReconcile(l *batch.Launcher) (*scheduling.Job, error) {
    tr, err := scheduling.ParseCron("0 2 * * *")
    if err != nil {
        return nil, err
    }
    n := &NightlyReconcile{Launcher: l}
    return scheduling.NewJob("nightly-reconcile", tr, n.Run)
}

func (n *NightlyReconcile) Run(ctx context.Context) error {
    _, err := n.Launcher.Launch(ctx, "reconcile", batch.Params{
        "date": time.Now().Format("2006-01-02"),
    })
    return err
}
```

Startup and manual launches share the same repository, so restart semantics are
identical regardless of how a run was triggered.

### Progress store (JobRepository)

The runner picks a repository in three steps:

1. If `spring.batch.repository` is set, it must name an existing repo bean.
   Missing is a **fail-fast startup error**.
2. Otherwise, if exactly one repo bean exists, it is used (the common case for
   an app that imports one durable backend, e.g. `starter-batch-redis`).
3. Otherwise, the runner falls back to `NewMemoryRepository()`. This is
   **in-process only** — a crash loses all progress. Fine for tests and demos.

Multiple repo beans without an explicit `spring.batch.repository` is a
**fail-fast startup error** — silently picking one would surprise the operator.

### Graceful shutdown

On `SIGTERM` the runner cancels every in-flight startup launch and waits for
them to finish, bounded by `spring.batch.drain-timeout` (default `30s`). A step
that honours its context returns promptly and leaves the step in `stopped`
state, which is *restartable* on the next boot from the last committed
checkpoint.

### Configuration reference

| Key                                            | Default | Description                                                                                              |
|------------------------------------------------|---------|----------------------------------------------------------------------------------------------------------|
| `spring.batch.enabled`                         | `true`  | Enable the runner (active once ≥1 `JobDefinition` bean).                                                 |
| `spring.batch.repository`                      | —       | Name of a `JobRepository` bean to use as the progress store.                                             |
| `spring.batch.drain-timeout`                   | `30s`   | Max time `Stop` waits for in-flight startup launches.                                                    |
| `spring.batch.jobs.<name>.run-on-startup`      | `false` | When `true`, launch the job once after the application is ready.                                         |
| `spring.batch.jobs.<name>.params.<k>`          | —       | Startup launch parameters. Together with the job name they identify the job instance in the repository. |

### Log tag

Runtime logs from the runner carry the tag `_app_batch`. Tune them independently
of the main log by binding a logger to the tag:

```properties
logger.batch.type=Logger
logger.batch.level=WARN
logger.batch.tag=_app_batch
```

## Restart Semantics

- Progress commits AFTER a chunk's write succeeds. A crash between write and
  commit replays that chunk on restart — writers must be idempotent for
  exactly-once effect.
- A completed step is skipped on restart; an interrupted step resumes from its
  persisted `Checkpoint` (if the reader implements `Checkpointer`).
- Two runs with the same `(job name, params)` are the same instance; the second
  call resumes the first.

## Example

See [`examples/basic/`](examples/basic/) for a runnable demo (Redis-backed
repository, crash/resume smoke). See [USAGE.md](USAGE.md) for the full reference.
