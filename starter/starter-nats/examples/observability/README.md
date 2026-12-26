# starter-nats observability example

Shows the observability signals a NATS producer/consumer produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The smoke checks actuator probes, OTel
metrics and the exported trace span.

> Requires a running NATS service. `check.sh` starts NATS via docker compose.

## Run

```bash
./check.sh
```
