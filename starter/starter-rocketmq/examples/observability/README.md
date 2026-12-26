# starter-rocketmq observability example

Shows the observability signals a RocketMQ producer/consumer produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The smoke runs a publish/consume round
trip, checks the actuator probes, verifies OTel metrics and asserts the
exported trace span.

> Requires a running RocketMQ service. `check.sh` starts RocketMQ via docker compose.

## Run

```bash
./check.sh
```
