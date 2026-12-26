# starter-elasticsearch Example

Basic usage of starter-elasticsearch: connect to Elasticsearch, run HealthCheck
and Index/Get/Search against the `docs` instance.

> Requires a running Elasticsearch service. `check.sh` starts Elasticsearch via
> docker compose.

## Manual Testing

Start Elasticsearch first:
```bash
docker compose up -d
cd starter/starter-elasticsearch/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Elasticsearch via docker compose and runs the
Index/Get/Search smoke. Sibling examples cover the other topics: `../discovery`,
`../driver`, `../governance`, `../observability` and `../load`.
