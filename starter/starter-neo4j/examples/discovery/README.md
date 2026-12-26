# starter-neo4j discovery example

Shows the Neo4j client resolving its seed address through a discovery backend
instead of a configured URI host: the `disc` instance names `neo4j-cluster`, a
discovery backend resolves it, and a Cypher round-trip reaches the resolved
endpoint.

> Requires a running Neo4j service. `check.sh` starts Neo4j via docker compose.

## Run

```bash
./check.sh   # docker-gated smoke
```
