# starter-kratos/http observability example

[English](README.md) | [中文](README_CN.md)

## What it teaches

OpenTelemetry through kratos' native `tracing` and `metrics` middleware, installed on the transport server inside `RegisterFunc` (`s.HTTP().Use`) and run through `ctx.Middleware`. Spans go to an in-memory exporter and the counter to a manual reader, so the example is fully offline.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18231
spring.kratos-http.api.name=kratos-http-observability
spring.kratos-http.api.register-func=apiRegister
```

## Manual testing

```bash
curl -i http://127.0.0.1:18231/greet
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the server on 18231; the self-test sends a `traceparent`, reads back a server span under the caller's trace id, and sums the request counter. Requires `SMOKE OK` and a released port.
