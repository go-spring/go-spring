# starter-redigo Example

One example for starter-redigo: the client's own features plus the framework
capabilities every starter composes the same way.

## Features

- **Redigo**: strings (SET/GET), counters (INCR), expiry (EXPIRE/TTL) and the chunked pipeline (`max-batch-size=2` → 2+2+1 writes)
- **Customization**: a custom `Driver` bean registered as `another` beside the bundled `DefaultDriver` and selected by `driver=another` on both instances, fed from the config file (`driver.go`); an instance addressed through a discovery backend (`discovery.go`)
- **Governance**: a rate-limit rule in `conf/ratelimit.properties` limits `INCR` on the `cache` instance to 5/s; a burst is partly rejected with `ErrRateLimited` while other commands run ungoverned (`governance.go`)
- **Health**: the pool's `health.Indicator` is aggregated by starter-actuator on `:9370` (`/readyz`, `/health`)
- **Observability**: OTel is always on. The default profile exports nothing; the `otel` profile exports traces to Jaeger and serves Prometheus `/metrics` on `:9370`

## Layout

```
main.go                 core features + self-asserting smoke walk
driver.go               custom Driver bean, config-file input
discovery.go            static discovery backend for the "discovery" instance
governance.go           file source for the rate-limit root
conf/app.properties     base profile
conf/app-otel.properties  "otel" profile: OTLP → Jaeger
conf/ratelimit.properties  governance rules (watched live)
check.sh                runs base, then "otel"
```

## Manual Testing

Requires Redis (`docker compose up -d`):

```bash
cd starter-redigo/examples/basic/README_CN.md
docker compose up -d
go run . -manual
```

In another terminal:

```bash
curl http://127.0.0.1:9370/readyz        # health (redis pool)
redis-cli get key                        # written by the smoke walk
```

To see traces in Jaeger, start it under the `otel` compose profile and run the
`otel` Spring profile:

```bash
docker compose --profile otel up -d      # + Jaeger on :16686 / :4317
GS_SPRING_PROFILES_ACTIVE=otel go run . -manual
# then drive it and open http://localhost:16686
```

## Smoke Test

```bash
./check.sh
```

`check.sh` brings up Redis via docker compose, runs the example under the base
profile, then brings up Jaeger and runs it again under the `otel` profile
(traces must reach Jaeger). Exit code 0 means pass.
