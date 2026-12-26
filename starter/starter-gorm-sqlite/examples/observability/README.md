# starter-gorm-sqlite observability example

Shows the observability signals a GORM client produces with no
application-side instrumentation: importing `starter-otel` and
`starter-actuator` is the whole wiring. The example runs one create, then
self-asserts:

- the `db_client_operation_duration_seconds` metric labelled `db_system=sqlite`
  / `db_operation=create` on the actuator `/metrics`;
- the GORM operation span (with `db.system=sqlite`) written to stdout;
- the connection-pool counters through `gormcore.Stats(db.DB)` and
  `s.DB.Stats()`;
- the GORM access log line in the run output.

No docker needed — SQLite is in-process.

## Run

```bash
go run .
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
go run . -manual
```
