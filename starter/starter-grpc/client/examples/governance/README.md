# starter-grpc/client governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running gRPC client. The
rules target the connection's real service label, `grpc:echo` (the label
`StarterGRPCClient.GovernLabel("echo")` registers): the starter's default unary
interceptor hands every RPC to the entry's governance executor (assembled at
construction via `runtime.ExecutorFor`), the same as the other client starters.

- `conf/timeoutretry.properties` — timeout/retry: a tight timeout makes a slow
  RPC fail with `chain.ErrCallTimeout` (or the underlying
  `context.DeadlineExceeded`); restoring the budget lets the same call through.
  With retries off a one-shot `Unavailable` fails the RPC, while one retry
  recovers it.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next RPC fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

The smoke rewrites each file while the app runs, so it proves the rules take
effect without a restart. This is **governance** hot reload; ordinary
application configuration hot reload uses `gs.Dync[T]` +
`gs.RefreshProperties` and is demonstrated by the `starter-config-*` examples.

No docker is required: the Echo backend runs in-process.

Sibling examples: `../basic` (minimal direct call) and `../discovery` (service
discovery, load balancing and instance eviction/recovery/kill).

## Run

```bash
./check.sh
```
