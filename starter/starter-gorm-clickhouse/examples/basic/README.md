# starter-gorm-clickhouse Example

Basic usage of starter-gorm-clickhouse: connect to ClickHouse through GORM, run
AutoMigrate (MergeTree), CRUD and a batch insert against the `primary` instance.

> Requires a running ClickHouse service. `check.sh` starts ClickHouse via docker
> compose.

## Manual Testing

Start ClickHouse first:
```bash
docker compose up -d
cd starter/starter-gorm-clickhouse/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts ClickHouse via docker compose and runs the CRUD/batch smoke.
Sibling examples cover the other topics: `../discovery`, `../governance`,
`../observability`, `../driver` and `../load`.
