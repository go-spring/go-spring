# starter-kratos/grpc middleware example

[English](README.md) | [中文](README_CN.md)

## What it teaches

The two kratos extension points together. Two entries (`api`, `admin`), each served by its own `Server` bean, install a native kratos middleware with `Instance.GRPC.Use("/*", ...)`; the middleware writes `x-instance` on the reply header. Each `Server` bean contributes a native `kratos.Option` — a `kratos.Registrar` — so both `kratos.App`s register into the shared recorder on start.

## Configuration

```properties

spring.kratos-grpc.api.addr=127.0.0.1:18111
spring.kratos-grpc.api.name=kratos-grpc-middleware-api

spring.kratos-grpc.admin.addr=127.0.0.1:18112
spring.kratos-grpc.admin.name=kratos-grpc-middleware-admin
```

## Manual testing

```bash
grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18111 example.v1.Greeter/Greet ; grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18112 example.v1.Greeter/Greet
```

`smoke.Run` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs two instances on 18111/18112. The self-test proves each instance ran its own `Server` bean, that the native middleware stamped `x-instance`, and that the `Server` registrar recorded both configured names. Requires a zero exit and released ports.
