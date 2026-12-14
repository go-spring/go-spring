# starter-kratos/grpc middleware example

[English](README.md) | [中文](README_CN.md)

## What it teaches

The two kratos extension points together. Two entries (`api`, `admin`) select their own named `RegisterFunc` beans, each installing a native kratos middleware with `s.GRPC().Use("/*", ...)`; the middleware writes `x-instance` on the reply header. An `OptionsFunc` contributes a native `kratos.Option` — a `kratos.Registrar` — so both `kratos.App`s register into the shared recorder on start.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18111
spring.kratos-grpc.api.name=kratos-grpc-middleware-api
spring.kratos-grpc.api.register-func=apiRegister

spring.kratos-grpc.admin.addr=127.0.0.1:18112
spring.kratos-grpc.admin.name=kratos-grpc-middleware-admin
spring.kratos-grpc.admin.register-func=adminRegister
```

## Manual testing

```bash
grpcurl -plaintext -d '{}' 127.0.0.1:18111 middleware.Tag/Get ; grpcurl -plaintext -d '{}' 127.0.0.1:18112 middleware.Tag/Get
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs two instances on 18111/18112. The self-test proves each instance ran its own named `RegisterFunc` bean, that the native middleware stamped `x-instance`, and that the `OptionsFunc` registrar recorded both configured names. Requires `SMOKE OK` and released ports.
