# starter-mongodb / example-load

Load-test binary for starter-mongodb. Drives an upsert + findOne round-trip on a
MongoDB collection (resilience rules hot-reloadable) using the shared
`cloud/experimental/loadtest` harness, printing throughput / latency percentiles / error
breakdown.

## Run

```bash
./check.sh                                   # docker-gated smoke (needs docker)
go run . -concurrency=32 -duration=10s       # or run directly against a MongoDB
```

## Set fire

The two rule files are watched live (`source.go` wires one file source per
control-plane root; the roots are imported by `main.go`):

```properties
# conf/timeoutretry.properties — tighten the per-command budget
services[0].rules[0].timeout=5ms
services[0].rules[0].retry.max-retries=1
# conf/breaker.properties — trip on command errors, not on dials
services[0].rules[0].error-threshold=20
services[0].rules[0].open-duration=5s
```

Edit either while the loop runs — the error breakdown's `timeout` / `circuit`
counts climb and p99 rises as the policy bites.

## Notes

- The op is idempotent: `UpdateOne` upserts `{_id:"load", v:"v"}`, then `FindOne`
  reads it back — safe to hammer and leaves a single doc behind.
- Resilience is enforced per command through the wrapper (`run.go` in the
  starter): timeout, retry and breaker all see every `update`/`find`, warm pool
  or not. Writes (the upsert) are never retried by the governance layer unless
  `retry-writes=true` — the rule above retries the `find` only.
