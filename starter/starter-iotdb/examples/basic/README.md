# starter-iotdb basic example

[English](README.md) | [中文](README_CN.md)

This example is a self-asserting smoke application for `starter-iotdb`
(`smoke.Run`). It starts one IoTDB 2.0.10 server and three clients:

- `admin` — table model, no database: creates the table database. Its pool is
  limited to one session so the app can verify that commented `USE` statements
  are refused and do not leak database state into the next unqualified
  statement; an unqualified `CREATE TABLE` after them must still fail.
- `table` — table model, database `iotdb_smoke_table`: creates a table, writes a
  relational tablet through `Client.Insert`, and reads the row back.
- `tree` — tree model: creates a tree database and a timeseries, writes a
  time-series tablet through `Client.Insert`, and reads the row back.

The table and tree clients also run `HealthCheck`. The app prints
`IoTDB round trip OK: table=21.5 tree=22.5`, prints `SMOKE OK`, and exits
(SIGTERM) on success; any failure exits non-zero.

## Prerequisites

- Go 1.27 or newer.
- Docker with the Compose v2 plugin. The `apache/iotdb:2.0.10-standalone` image is
  used; the compose service sets `dn_rpc_address=0.0.0.0` and caps its heap because
  the image otherwise listens only on the container loopback / sizes its heap from
  the host.

## Run

```bash
docker compose -p gs-iotdb-example up -d
# wait until the service reports healthy
go run .
```

The expected output line is:

```
IoTDB round trip OK: table=21.5 tree=22.5
```

Manual exploration mode keeps the application running (it will wait for the
server you point it at instead of running the smoke and exiting):

```bash
go run . -manual
```

Clean up with:

```bash
docker compose -p gs-iotdb-example down -v
```

The repository smoke script runs the same flow and tears the container down:

```bash
./check.sh
```

`check.sh` skips with a warning when Docker is unavailable and needs `go` in
`PATH` to build and run the example. Use `down -v` before rerunning manually:
the example's tree-model setup uses plain `CREATE DATABASE` and
`CREATE TIMESERIES` because the 2.0.10 tree parser does not accept
`IF NOT EXISTS` for those statements.

## Configuration

`conf/app.properties` defines the three entries. `admin.ping=true` exercises the
opt-in startup probe and `admin.pool.max-active=1` forces session reuse in the
commented-`USE` regression check; the table and tree instances are lazy because
their databases/timeseries do not exist until the app creates them. The image
ships the `root`/`root` credentials used by the example.
