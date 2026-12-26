# starter-asynq governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running Asynq producer:

- `conf/timeoutretry.properties` — timeout/retry: a tiny timeout expires the
  enqueue context before Redis is reached, so the call fails with
  `chain.ErrCallTimeout`; restoring the rule lets calls through again.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next enqueue fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

The smoke rewrites each file while the app runs, so it proves the rules take
effect without a restart. The worker also runs, so the baseline enqueue is
proven end to end. This is **governance** hot reload; ordinary application
configuration hot reload uses `gs.Dync[T]` + `gs.RefreshProperties` and is
demonstrated by the `starter-config-*` examples.

> Requires a running Redis service. `check.sh` starts Redis via docker compose.

## Run

```bash
./check.sh
```
