# starter-pulsar observability example

Shows the observability signals a Pulsar producer/consumer produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The smoke checks the actuator probes,
OTel metrics and the exported trace span.

> Requires a running Pulsar service. `check.sh` starts Pulsar via docker compose.

## Run

```bash
./check.sh
```
