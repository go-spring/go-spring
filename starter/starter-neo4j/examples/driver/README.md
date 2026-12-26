# starter-neo4j driver example

Shows the per-instance Driver seam: a custom Driver bean selected by the
entry's `${driver}` key wraps the bundled `DefaultDriver`. The example builds
its client through `AnotherNeo4jDriver`, runs HealthCheck and a Cypher
round-trip, and asserts the custom driver was invoked.

> Requires a running Neo4j service. `check.sh` starts Neo4j via docker compose.

## Run

```bash
./check.sh   # the smoke test
```
