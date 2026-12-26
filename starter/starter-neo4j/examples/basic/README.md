# starter-neo4j Example

Basic usage of starter-neo4j: connect to Neo4j, run HealthCheck and Cypher
CRUD against the `graph` instance.

> Requires a running Neo4j service. `check.sh` starts Neo4j via docker compose.

## Manual Testing

Start Neo4j first:
```bash
docker compose up -d
cd starter/starter-neo4j/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Neo4j via docker compose and runs the Cypher CRUD smoke.
Sibling examples cover the other topics: `../discovery`, `../driver`,
`../governance`, `../observability` and `../load`.
