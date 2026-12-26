# starter-redigo / example-load

A **load-test** binary for starter-redigo. It builds a redigo pool, fans out N
workers running SET/GET against a real Redis for a fixed duration, and prints
throughput, latency percentiles, and an error breakdown.

## Run

```bash
./check.sh                                   # docker-gated smoke (needs docker)
go run . -concurrency=32 -duration=10s       # or run directly against a Redis
```
