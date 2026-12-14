# starter-kratos/http middleware example

[English](README.md) | [中文](README_CN.md)

## What it teaches

The two kratos extension points together. Two entries (`api`, `admin`) select their own named `RegisterFunc` beans, each installing a native kratos middleware with `s.HTTP().Use("/*", ...)`; the handler runs the chain through `ctx.Middleware`. An `OptionsFunc` contributes a native `kratos.Option` — a `kratos.Registrar` — shared by both apps.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18211
spring.kratos-http.api.name=kratos-http-middleware-api
spring.kratos-http.api.register-func=apiRegister

spring.kratos-http.admin.addr=127.0.0.1:18212
spring.kratos-http.admin.name=kratos-http-middleware-admin
spring.kratos-http.admin.register-func=adminRegister
```

## Manual testing

```bash
curl -i http://127.0.0.1:18211/whoami ; curl -i http://127.0.0.1:18212/whoami
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs two instances on 18211/18212. The self-test checks each body and `X-Instance` header (named `RegisterFunc` selection plus native middleware) and that the registrar recorded both instances. Requires `SMOKE OK` and released ports.
