# starter-neo4j observability example

Shows the observability signals a Neo4j client produces with no application-side
instrumentation: importing `starter-otel` and `starter-actuator` is the whole
wiring. The example runs one Cypher round-trip, then self-asserts:

- the actuator `/health` and `/readyz` probes are UP;
- the OTel metrics endpoint on `:9370/metrics` serves Go runtime metrics;
- a Neo4j operation span is exported to stdout;
- the Neo4j access log line is in the run output.

> Requires a running Neo4j service. `check.sh` starts Neo4j via docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d neo4j
go run . -manual
```
