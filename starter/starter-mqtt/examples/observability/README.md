# starter-mqtt observability example

Shows the observability signals an MQTT producer/consumer produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The smoke checks actuator probes, OTel
metrics and the exported trace span.

> Requires a running MQTT broker. `check.sh` starts Mosquitto via docker compose.

## Run

```bash
./check.sh
```
