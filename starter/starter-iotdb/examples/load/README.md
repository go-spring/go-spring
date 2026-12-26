# starter-iotdb / example-load

Load-test binary for starter-iotdb. Drives a tablet insert + query round-trip
against a tree-model device using the shared `cloud/experimental/loadtest`
harness, printing throughput / latency percentiles / error breakdown.

## Run

```bash
./check.sh                                   # docker-gated smoke (needs docker)
go run . -concurrency=32 -duration=10s       # or run directly against an IoTDB
```

## Notes

- Each operation writes a tablet at a unique timestamp and reads the latest row
  back, so the workload stays append-only and safe to run against a live server.
- Resilience is enforced per call through the wrapper: timeout, retry and
  breaker all see every `insert` and `query`, warm pool or not.
