# starter-cassandra governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running Cassandra client:

- `conf/timeoutretry.properties` — timeout/retry: a tight timeout makes a slow
  query time out (`chain.ErrCallTimeout` or `context.DeadlineExceeded`; gocql
  honors context cancellation); restoring the budget lets the slow query through
  again.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next call fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

CQL has no sleep statement, so the example runs a local TCP proxy in front of
the node; the smoke enables its delay for the timeout/breaker checks. The rules
are keyed on `cassandra:127.0.0.1:19042`, the client's configured service label.

> Requires a running Cassandra service. `check.sh` starts Cassandra via docker
> compose under the unique `gs-cassandra-governance` project.

## Run

```bash
./check.sh
```
