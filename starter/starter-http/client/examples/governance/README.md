# starter-http/client governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running declarative HTTP
client:

- `conf/timeoutretry.properties` — timeout/retry: a tight timeout makes a slow
  call fail with a timeout (`chain.ErrCallTimeout` or the underlying
  `context.DeadlineExceeded`); restoring the budget lets the same call through.
  With retries off a one-shot 500 fails the call, while one retry recovers it.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next call fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

The client honors context cancellation, so the timeout rule aborts the slow
call promptly. The smoke rewrites each file while the app runs, so it proves
the rules take effect without a restart. This is **governance** hot reload;
ordinary application configuration hot reload uses `gs.Dync[T]` +
`gs.RefreshProperties` and is demonstrated by the `starter-config-*` examples.

## Run

```bash
./check.sh
```

No docker is required: the guarded backend runs in-process.
