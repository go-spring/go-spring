# starter-mongodb Example

Basic usage of starter-mongodb: connect to MongoDB through the `a` instance and
run HealthCheck plus InsertOne/FindOne/UpdateOne.

> Requires a running MongoDB service. `check.sh` starts MongoDB via docker
> compose.

## Manual Testing

Start MongoDB first:
```bash
docker compose up -d
cd starter/starter-mongodb/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts MongoDB via docker compose and runs the CRUD smoke. Sibling
examples cover the other topics: `../discovery`, `../governance`,
`../observability` and `../load`.
