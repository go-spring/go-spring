# starter-gorm-clickhouse Example

Run this example to test ClickHouse connectivity via `starter-gorm-clickhouse`.

## Features

- **Database connection**: Connect to ClickHouse via GORM
- **Version query**: Run `SELECT version()` to verify connectivity

> Requires ClickHouse service running. `check.sh` starts ClickHouse via docker compose.

## Manual Testing

Start ClickHouse first:
```bash
# Start ClickHouse
docker compose up -d

# Run example (manual mode, keeps running)
cd starter/starter-gorm-clickhouse/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts ClickHouse via docker compose, runs the example and verifies connectivity, exit code 0 means pass.
