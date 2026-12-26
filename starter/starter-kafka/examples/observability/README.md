# starter-kafka observability example

Shows the observability signals a Kafka producer/consumer produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The smoke runs a publish/consume round
trip, checks the actuator `/health` and `/readyz` probes, verifies the OTel
metrics on `/metrics` and asserts the exported trace span.

> Requires a running Kafka service. `check.sh` starts Kafka via docker compose.

## Run

```bash
./check.sh
```
