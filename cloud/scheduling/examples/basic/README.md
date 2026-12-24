# scheduling Example

Demonstrates the `cloud/scheduling` package wired into the IoC container: the
jobs are `*scheduling.Job` beans, and importing the package registers the
`gs.Server` that drives them.

## Features

- **Fixed-rate tasks**: `tick` fires on a fixed period anchored on each planned fire time
- **Fixed-delay tasks**: `delay` fires a fixed interval after the previous run finishes
- **Cron tasks**: `beat` is wired with a cron trigger (too slow to fire in the smoke window — wiring only)
- **Distributed lock**: `locked` runs only when it wins the `lock.Locker`, so replicas de-duplicate fires
- **Job with dependency injection**: `report` is a `*scheduling.Job` built from a bound
  method of a struct — its constructor receives config bound from `spring.example.*`
  (via `gs.TagArg`), and the bean's `Condition` reads the `report-enabled` switch.
  This is the form to reach for when a job needs beans or bound configuration.

## Manual Testing

```bash
cd cloud/scheduling/examples/basic
go run . -manual
```

The service keeps running. Press Ctrl+C to exit. Without `-manual`, `runTest()` executes automatically and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for self-test to complete, exit code 0 means pass.
