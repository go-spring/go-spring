# starter-iotdb observability example

Shows the observability signals an IoTDB client produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The example runs one tablet insert and
one query, then self-asserts:

- the actuator `/health` and `/readyz` probes are UP;
- the OTel metrics endpoint on `:9370/metrics` serves Go runtime metrics;
- an IoTDB operation span is exported to stdout;
- the IoTDB access log line is in the run output.

> Requires a running IoTDB service. `check.sh` starts IoTDB via docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d iotdb
go run . -manual
```
