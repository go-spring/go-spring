# starter-mongodb / example-load

Load-test binary for starter-mongodb. Drives an upsert + findOne round-trip on a
MongoDB collection using the shared `cloud/experimental/loadtest` harness,
printing throughput / latency percentiles / error breakdown.

## Run

```bash
./check.sh                                   # docker-gated smoke (needs docker)
go run . -concurrency=32 -duration=10s       # or run directly against a MongoDB
```

## Notes

- The op is idempotent: `UpdateOne` upserts `{_id:"load", v:"v"}`, then `FindOne`
  reads it back — safe to hammer and leaves a single doc behind.
- Resilience is enforced per command through the wrapper (`run.go` in the
  starter): timeout, retry and breaker all see every `update`/`find`, warm pool
  or not. Writes (the upsert) are never retried by the governance layer unless
  `retry-writes=true`.
