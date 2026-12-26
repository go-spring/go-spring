# starter-elasticsearch observability example

Shows the observability signals an Elasticsearch client produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The example runs HealthCheck and one
Index, then self-asserts:

- the actuator `/health` and `/readyz` probes are UP;
- the OTel metrics endpoint on `:9370/metrics` serves Go runtime metrics;
- an Elasticsearch operation span (with `db.system=elasticsearch`) is exported
  to stdout.

> Requires a running Elasticsearch service. `check.sh` starts Elasticsearch via
> docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d elasticsearch
go run . -manual
```
