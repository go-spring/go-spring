# starter-echo Example

One example for starter-echo: the server's own features plus the framework
capabilities every starter composes the same way.

## Features

- **Routing**: `/echo/:name` path parameter + JSON response; `/api/greet` query-parameter route group
- **Middleware**: custom `X-App` response header; built-in `X-Request-Id` and opt-in `SecureHeaders` security headers
- **Health Check**: the starter-served `/healthz`; the actuator's `/readyz` and `/health` on `:9370`
- **Governance**: an inbound rate-limit rule in `conf/admission.properties` limits the instance to 10/s with a 500ms queue; a concurrent burst on `/limited` is partly shed with HTTP 429 (`governance.go`)
- **Observability**: OTel is always on. The default profile exports nothing; the `otel` profile exports traces to Jaeger and serves Prometheus `/metrics` on `:9370`

## Layout

```
main.go                    routes, handlers + self-asserting smoke walk
governance.go              file source for the inbound admission root
conf/app.properties        base profile
conf/app-otel.properties   "otel" profile: OTLP → Jaeger
conf/admission.properties  governance rules (watched live)
check.sh                   runs base, then "otel"
```

## Manual Testing

Terminal 1, start the service and keep it running (no external service needed):

```bash
cd starter-echo/example
go run . -manual
```

Terminal 2, run verification commands:

```bash
curl http://localhost:8002/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8002/api/greet?name=world'
# -> {"message":"Hi, world"}

curl -v http://localhost:8002/echo/echo 2>&1 | grep -i x-app
# -> X-App: go-spring

curl -v http://localhost:8002/echo/echo 2>&1 | grep -i x-request-id
# -> X-Request-Id: <uuid>

curl http://localhost:8002/healthz
# -> ok

curl http://127.0.0.1:9370/readyz
# -> {"status":"UP"}
```

To see traces in Jaeger, start it under the `otel` compose profile and run the
`otel` Spring profile:

```bash
docker compose --profile otel up -d      # Jaeger on :16686 / :4317
GS_SPRING_PROFILES_ACTIVE=otel go run . -manual
# then drive it and open http://localhost:16686
```

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example under the base profile, then brings up Jaeger and
runs it again under the `otel` profile (traces must reach Jaeger). Exit code 0
means pass.
