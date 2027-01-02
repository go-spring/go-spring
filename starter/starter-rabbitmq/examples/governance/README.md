# starter-rabbitmq governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running RabbitMQ producer:
timeout/retry, circuit breaker and rate limit. The smoke rewrites each rule
file while the app runs and asserts the new rule takes effect without a restart.

Note: RabbitMQ publish is a fire-and-forget hand-off — `amqp091-go`'s
`PublishWithContext` ignores the context, so a timeout cannot fail a publish
synchronously. The timeout/retry rule file is wired and hot-reloaded, while the
smoke asserts the rate-limit and breaker rules: the breaker is tripped by an
outbound fault rule (a `rate=1` rule written into `conf/fault.properties`) that
fails the publish inside the governed chain, so the failure counts against the
breaker and the next publish gets `ErrCircuitOpen`.

This is governance hot reload; ordinary application configuration hot reload
uses `gs.Dync[T]` + `gs.RefreshProperties` and is demonstrated by the
`starter-config-*` examples.

> Requires a running RabbitMQ service. `check.sh` starts RabbitMQ via docker compose.

## Run

```bash
./check.sh
```
