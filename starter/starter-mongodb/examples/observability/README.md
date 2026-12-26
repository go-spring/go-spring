# starter-mongodb observability example

Shows the observability signals a MongoDB client produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The example runs one insert and one
find, then self-asserts:

- the actuator `/health` and `/readyz` probes are UP;
- the OTel metrics endpoint on `:9370/metrics` serves Go runtime metrics;
- a MongoDB operation span is exported to stdout;
- the MongoDB access log line is in the run output.

> Requires a running MongoDB service. `check.sh` starts MongoDB via docker
> compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d mongodb
go run . -manual
```
