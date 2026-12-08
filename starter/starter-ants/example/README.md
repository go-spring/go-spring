# starter-ants Example

Goroutine pool management for `starter-ants`.

## Features

- **Concurrent Task Submission**: Submit 100 tasks to the CPU pool and verify all complete
- **Instance Isolation**: `io` and `cpu` pools have independent capacities (2 vs 8)
- **Non-blocking Overload Protection**: `io` pool capacity is 2; submitting when full in non-blocking mode returns `ants.ErrPoolOverload`
- **Pool Metrics**: `Running`/`Free`/`Cap`/`Waiting` are readable directly off `Pool` and exported as OTel gauges via `Observer`
- **Panic Handling**: Task panics are bridged into the shared `goutil.ReportPanic` chain without crashing the worker
- **PoolObserver**: Custom `PoolObserver` bean is collected by the container and wraps every submitted task

## Manual Testing

```bash
cd starter/starter-ants/example
go run . -manual
```

The program keeps running. Press Ctrl+C to exit. Without `-manual`, `runTest()` runs automatically and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example, asserts the expected output markers, and exits 0 on pass.
