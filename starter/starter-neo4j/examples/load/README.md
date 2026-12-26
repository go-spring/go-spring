# starter-neo4j / example-load

Load-test binary for starter-neo4j. Drives a MERGE + count Cypher round-trip
through a Neo4j driver using the shared `cloud/experimental/loadtest` harness,
printing throughput / latency percentiles / error breakdown.

## Run

```bash
./check.sh                                   # docker-gated smoke (needs docker)
go run . -concurrency=32 -duration=10s       # or run directly against a Neo4j
```

## Notes

- The op is `MERGE (n:LoadNode {id:$id}) RETURN count(n)` — an idempotent write
  plus a read in a single Cypher call; the node is reused across iterations.
- Resilience for Neo4j is enforced per governed call: `Session.Run`,
  `ExecuteRead` and `ExecuteWrite` go through the client's chain, so timeout,
  retry, breaker and limiter apply to the Cypher call itself. Calls on `Raw()`
  bypass governance and observability.
