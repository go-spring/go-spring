# starter-elasticsearch Example

Elasticsearch client with starter-elasticsearch.

## Features

- **Cluster Connectivity**: Verify ES cluster connection via HealthCheck
- **Index Operations**: Create index, write document, query document

> Requires a running Elasticsearch service. `check.sh` starts ES via docker compose.

## Manual Testing

Start Elasticsearch first:
```bash
# Start ES
docker compose up -d

# Run example (manual mode, keep running)
cd starter/starter-elasticsearch/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

The service keeps running. Press `Ctrl+C` to exit.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Elasticsearch via docker compose, runs the example and verifies operations, exit code 0 means pass.