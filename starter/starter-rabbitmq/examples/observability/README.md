# starter-rabbitmq observability example

Shows the observability signals a RabbitMQ producer produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The smoke publishes through the managed
Publisher and verifies the actuator probes, the OTel metric and the exported
trace span.

> Requires a running RabbitMQ service. `check.sh` starts RabbitMQ via docker compose.

## Run

```bash
./check.sh
```
