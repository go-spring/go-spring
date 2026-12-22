# starter-mongodb Example

Run this example to test the MongoDB client with `starter-mongodb`.

## Features

- **Health Check**: Verify MongoDB cluster connectivity
- **CRUD Operations**: Insert documents, query documents
- **Connection Pool**: Connection pool configuration and management

> Requires MongoDB service running. `check.sh` starts MongoDB via docker compose.

## Manual Testing

Start MongoDB first:
```bash
# Start MongoDB
docker compose up -d

# Run example (manual mode, keep running)
cd starter/starter-mongodb/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts MongoDB via docker compose, runs the example and verifies operations, exit code 0 means pass.
