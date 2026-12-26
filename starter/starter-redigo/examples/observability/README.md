# starter-redigo observability example

Shows the observability signals a redigo pool produces with no application-side
instrumentation: importing `starter-otel` and `starter-actuator` is the whole
wiring. The example runs a minimal SET/GET, then self-asserts:

- the pool's `health.Indicator` is aggregated on `/health` and `/readyz` on
  `:9370`;
- the OTel metrics endpoint on `:9370/metrics` serves Go runtime metrics;
- a redigo operation span is exported to stdout;
- the redigo access log line is in the run output.

> Requires a running Redis service. `check.sh` starts Redis via docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d redis
go run . -manual
```
