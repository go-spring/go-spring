# starter-gorm-sqlserver Example

Basic usage of starter-gorm-sqlserver: connect to SQL Server through GORM, run
AutoMigrate, CRUD and a transaction against the `primary` instance.

> Requires a running SQL Server service. `check.sh` starts SQL Server via docker
> compose.

## Manual Testing

Start SQL Server first:
```bash
docker compose up -d
cd starter/starter-gorm-sqlserver/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts SQL Server via docker compose and runs the CRUD/transaction
smoke. Sibling examples cover the other topics: `../discovery`, `../governance`,
`../observability`, `../driver` and `../load`.
