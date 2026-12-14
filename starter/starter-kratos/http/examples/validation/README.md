# starter-kratos/http validation example

[English](README.md) | [中文](README_CN.md)

## What it teaches

Request validation before business code. JSON decode failures, missing fields and out-of-range values become native kratos 400 errors from the handler, and a `/stats` route proves only validated requests incremented the business counter.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18221
spring.kratos-http.api.name=kratos-http-validation
spring.kratos-http.api.register-func=apiRegister
```

## Manual testing

```bash
curl -i -X POST -d '{"name":"world","age":30}' http://127.0.0.1:18221/greet ; curl -s http://127.0.0.1:18221/stats
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the server on 18221; the self-test sends one valid and three invalid payloads, then asserts `/stats` shows exactly one handled request. Requires `SMOKE OK` and a released port.
