# starter-gorm-sqlserver Example

Run this example to test SQL Server connectivity via `starter-gorm-sqlserver`.

## Features

- **Database connection**: Connect to SQL Server via GORM
- **Version query**: Run `SELECT @@VERSION` to verify connectivity

> Requires SQL Server service running. `check.sh` starts SQL Server via docker compose.

## Manual Testing

Start SQL Server first:
```bash
# Start SQL Server
docker compose up -d

# Run example (manual mode, keeps running)
cd starter/starter-gorm-sqlserver/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts SQL Server via docker compose, runs the example and verifies connectivity, exit code 0 means pass.
