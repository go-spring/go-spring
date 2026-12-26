# starter-milvus governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running Milvus client:

- `conf/timeoutretry.properties` — timeout/retry: a tiny timeout expires the
  RPC context before it reaches Milvus, so the call fails with a governed
  timeout; restoring the rule lets calls through again.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next RPC fast-fails with `chain.ErrCircuitOpen`; pushing a new
  rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

The smoke rewrites each file while the app runs, so it proves the rules take
effect without a restart. The rules name the client's real service label
`milvus:127.0.0.1:19530`. This is **governance** hot reload; ordinary application
configuration hot reload uses `gs.Dync[T]` + `gs.RefreshProperties` and is
demonstrated by the `starter-config-*` examples.

> Requires a running Milvus standalone service. `check.sh` starts etcd, minio
> and Milvus via docker compose.

## Run

```bash
./check.sh
```
