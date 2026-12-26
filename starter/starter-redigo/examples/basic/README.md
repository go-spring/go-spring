# starter-redigo Example

Basic usage of starter-redigo: connect to Redis through the `cache` instance
and run strings (SET/GET), counters (INCR), expiry (EXPIRE/TTL) and the chunked
pipeline (`max-batch-size=2` → 2+2+1 writes).

> Requires a running Redis service. `check.sh` starts Redis via docker compose.

## Manual Testing

Start Redis first:
```bash
docker compose up -d
cd starter/starter-redigo/examples/basic
go run .
```

Without `-manual` the self-test runs automatically, prints `SMOKE OK` when it
passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Redis via docker compose and runs the redigo feature smoke.
Sibling examples cover the other topics: `../discovery`, `../driver`,
`../governance`, `../observability` and `../load`.
