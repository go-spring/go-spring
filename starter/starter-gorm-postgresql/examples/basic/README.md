# starter-gorm-postgresql Example

Basic usage of starter-gorm-postgresql: connect to PostgreSQL through GORM, run
AutoMigrate, CRUD and a transaction against the `primary` instance.

> Requires a running PostgreSQL service. `check.sh` starts PostgreSQL via docker
> compose.

## Manual Testing

Start PostgreSQL first:
```bash
docker compose up -d
cd starter/starter-gorm-postgresql/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts PostgreSQL via docker compose and runs the CRUD/transaction
smoke. Sibling examples cover the other topics: `../discovery`, `../governance`,
`../observability`, `../driver` and `../load`.
