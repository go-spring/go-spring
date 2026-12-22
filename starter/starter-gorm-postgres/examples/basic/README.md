# starter-gorm-postgres Example

Run this example to test PostgreSQL connectivity via `starter-gorm-postgres`.

## Features

- **Database connection**: Connect to PostgreSQL via GORM
- **Version query**: Run `SELECT version()` to verify connectivity

> Requires PostgreSQL service running. `check.sh` starts PostgreSQL via docker compose.

## Manual Testing

Start PostgreSQL first:
```bash
# Start PostgreSQL
docker compose up -d

# Run example (manual mode, keeps running)
cd starter/starter-gorm-postgres/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts PostgreSQL via docker compose, runs the example and verifies connectivity, exit code 0 means pass.
