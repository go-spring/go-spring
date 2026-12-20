# starter-ants Example

Goroutine pool management for `starter-ants`.

## Features

- **Concurrent Task Submission**: Submit 100 tasks to the CPU pool, join them through their `*goutil.Status` handles and verify all complete
- **Instance Isolation**: `io` and `cpu` pools have independent capacities (2 vs 8)
- **Non-blocking Overload Protection**: `io` pool capacity is 2; submitting when full in non-blocking mode returns `ants.ErrPoolOverload`
- **Pool Metrics**: `Running`/`Free`/`Cap`/`Waiting` come back as one `Pool.Stats()` snapshot and exported as OTel gauges via `Observer`
- **SubmitValue**: a task returning a value is joined through `*goutil.ValueStatus`, the `goutil.GoValue` counterpart
- **Panic Handling**: Task panics are recovered by the `goutil.Task` wrapper and reported through the shared `goutil.OnPanic` chain without crashing the worker

## Manual Testing

```bash
cd starter/starter-ants/examples/basic
go run . -manual
```

The program keeps running. Press Ctrl+C to exit. Without `-manual`, `runTest()` runs automatically and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example, asserts the expected output markers, and exits 0 on pass.
