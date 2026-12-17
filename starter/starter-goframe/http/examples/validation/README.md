# starter-goframe/http Validation

[English](README.md) | [中文](README_CN.md)

Validation is goframe's: a typed handler's request carries `v` tags, and ghttp
parses and validates it before the business function runs. The starter validates
nothing.

## What it teaches

**1. `v` tags drive validation.** `Name` is required and length-bounded; `Age`
is an `integer` between 1 and 150 (kept as a string so the integer rule can
reject non-numeric input).

**2. Failures happen before the handler.** A handler-call counter stays at 1
across both invalid requests, proving neither reached the business code.

**3. The error mapping is the application's.** A small response middleware turns
goframe's validation error into a 400 JSON envelope. The starter has no opinion
on the response shape.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18083
spring.goframe-http.api.driver=api
spring.goframe-http.api.name=goframe-http-validation
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
curl -s -X POST http://127.0.0.1:18083/greet \
  -H 'Content-Type: application/json' \
  -d '{"name":"Go-Spring","age":"10"}'
curl -i -X POST http://127.0.0.1:18083/greet \
  -H 'Content-Type: application/json' -d '{"age":"10"}'
curl -i -X POST http://127.0.0.1:18083/greet \
  -H 'Content-Type: application/json' -d '{"name":"Go-Spring","age":"abc"}'
```

## Smoke test

```bash
./check.sh
```

The example self-asserts valid, missing-field and bad-type requests plus the
handler counter, prints `SMOKE OK`, and the script checks the marker plus a
graceful SIGTERM stop. No external service is needed.
