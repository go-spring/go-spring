# starter-oauth2-client governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running OAuth2 client's
business transport. The rules target the registration's service label,
`oauth2:downstream`:

- `conf/timeoutretry.properties` — timeout/retry: a tight timeout makes a slow
  call fail with `chain.ErrCallTimeout` (or the underlying
  `context.DeadlineExceeded`); restoring the budget lets the same call through.
  With retries off a one-shot 503 fails the call, while one retry recovers it.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next call fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.

The smoke rewrites each file while the app runs, so it proves the rules take
effect without a restart. This is **governance** hot reload; ordinary
application configuration hot reload uses `gs.Dync[T]` +
`gs.RefreshProperties` and is demonstrated by the `starter-config-*` examples.

The example starts an in-process authorization server (:9421) and protected
resource (:9422), so no external identity provider or docker is required.

Sibling examples: `../basic` (minimal client usage) and `../observability`
(trace export, metrics and actuator probes).

## Run

```bash
./check.sh
```
