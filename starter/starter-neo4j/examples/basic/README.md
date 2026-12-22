# starter-neo4j Example

Demonstrates Neo4j graph database client.

## Features

- **Connection health**: Verifies Neo4j database connectivity
- **Cypher queries**: Executes Cypher query statements
- **Multi-driver support**: Supports switching between different Neo4j drivers

> Requires Neo4j service running. `check.sh` starts Neo4j via docker compose.

## Manual Testing

Start Neo4j first:
```bash
# Start Neo4j
docker compose up -d

# Run example
cd starter/starter-neo4j/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Open `http://127.0.0.1:7474` in your browser to view Neo4j Browser.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Neo4j via docker compose, runs the example and verifies the query, exit code 0 means pass.
