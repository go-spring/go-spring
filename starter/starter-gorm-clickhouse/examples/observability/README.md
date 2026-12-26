# starter-gorm-clickhouse observability example

Shows the observability signals a GORM client produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The example runs one create, then
self-asserts:

- the `db_client_operation_duration_seconds` metric labelled
  `db_system=clickhouse` / `db_operation=create` on the actuator `/metrics`;
- the GORM operation span (with `db.system=clickhouse`) written to stdout;
- the connection-pool counters through `gormcore.Stats(db.DB)` and
  `s.DB.Stats()`;
- the GORM access log line in the run output.

> Requires a running ClickHouse service. `check.sh` starts ClickHouse via
> docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d clickhouse
go run . -manual
```
