# starter-gorm-sqlserver / example-load

Load-test binary for starter-gorm-sqlserver. Drives `SELECT 1` round trips
through a gorm SQL Server client using the shared
`cloud/experimental/loadtest` harness, printing throughput / latency percentiles / error
breakdown.

## Run

```bash
./check.sh                                   # docker-gated smoke (needs docker)
go run . -concurrency=32 -duration=10s       # or run directly against a SQL Server
```

## Notes

- The `op` is a `SELECT 1` round trip (via `db.WithContext(ctx).Raw(...).Scan`).
  The load-test targets client-side overhead (resilience / observability
  callbacks in the gorm processor chain), not raw DB throughput, so a trivial
  query isolates the client path cleanly.
- The `SA_PASSWORD=RootRoot1` meets the SQL Server 2022 complexity policy
  (upper + lower + digit). The `db=master` uses the built-in system database so
  no extra CREATE DATABASE step is needed.
- Connection keys (`spring.gorm.load.*`) live under the instance
  prefix; `resilience.*` is a top-level absolute property ref shared across all starters.
- SQL Server is slow to bootstrap in docker (the watchdog in `check.sh` allows
  90s; the TCP-wait loop allows 60s of retries).
