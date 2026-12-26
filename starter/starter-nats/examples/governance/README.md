# starter-nats governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running NATS producer:
timeout/retry, circuit breaker and rate limit. The smoke rewrites each rule
file while the app runs and asserts the new rule takes effect without a restart.

Note: core NATS publish is fire-and-forget — `Publisher.Publish` returns after
handing the message to the connection, so a tiny timeout cannot fail it
synchronously. The timeout/retry rule file is wired and hot-reloaded, while the
smoke asserts the rate-limit and breaker rules (the breaker is tripped by a
closed connection, which does fail inside the governed call).

This is governance hot reload; ordinary application configuration hot reload
uses `gs.Dync[T]` + `gs.RefreshProperties` and is demonstrated by the
`starter-config-*` examples.

> Requires a running NATS service. `check.sh` starts NATS via docker compose.

## Run

```bash
./check.sh
```
