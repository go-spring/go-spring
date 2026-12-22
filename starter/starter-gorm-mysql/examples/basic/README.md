# starter-gorm-mysql Example

MySQL database connectivity for starter-gorm-mysql.

## Features

- **Database connection**: Connect to MySQL via GORM
- **Version query**: Run `SELECT VERSION()` to verify connectivity

> Requires a running MySQL service. `check.sh` starts MySQL via docker compose.

## Manual Testing

Start MySQL first:
```bash
# Start MySQL
docker compose up -d

# Run example (manual mode, keeps running)
cd starter/starter-gorm-mysql/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

The service keeps running. Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts MySQL via docker compose, runs the example and verifies connectivity, exit code 0 means pass.

## Observability (the `otel` profile)

`conf/app-otel.properties` switches tracing to OTLP/gRPC at `127.0.0.1:4317`;
metrics stay on the actuator's `/metrics`. Importing `starter-otel` and
`starter-gorm-mysql` is the entire wiring — no per-component instrumentation
code exists in this example — so the CRUD above shows up as signals on both
pillars, and `check.sh` asserts both:

- **Traces**: after the `otel` run, Jaeger (started by `check.sh`) holds GORM
  query spans for service `gorm-mysql-example` tagged `db.system=mysql`,
  `db.operation` and `db.statement` — the observe plugin's semconv attributes.
- **Metrics**: `/metrics` serves `db_client_operation_duration_seconds` series
  labelled `db_system="mysql"` / `db_operation="create"` (asserted in-process
  by the `otel` run). Pool counters are the actuator's, not OTel metrics.

```bash
docker compose --profile otel up -d          # mysql + jaeger
GS_SPRING_PROFILES_ACTIVE=otel go run .      # smoke: self-asserts, exits
```