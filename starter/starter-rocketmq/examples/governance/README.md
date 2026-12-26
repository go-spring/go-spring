# starter-rocketmq governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running RocketMQ producer:
timeout/retry, circuit breaker and rate limit. The smoke rewrites each rule
file while the app runs and asserts the new rule takes effect without a restart.

This is governance hot reload; ordinary application configuration hot reload
uses `gs.Dync[T]` + `gs.RefreshProperties` and is demonstrated by the
`starter-config-*` examples.

> Requires a running RocketMQ service. `check.sh` starts RocketMQ via docker compose.

## Run

```bash
./check.sh
```
