# starter-kratos/grpc basic example

[English](README.md) | [中文](README_CN.md)

## What it teaches

One configured kratos gRPC server. A `RegisterFunc` bean (required) receives the live `Server` and registers a hand-written unary service on the native transport through `s.GRPC()`. The handler bean is injected, so the application's bean graph reaches the transport through the starter. Business failures travel as native gRPC status codes.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18101
spring.kratos-grpc.api.name=kratos-basic
spring.kratos-grpc.api.register-func=apiRegister
```

## Manual testing

```bash
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:18101 basic.Greeter/Greet
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the example on real ephemeral-free port 18101; the self-test calls the service, checks the greeting and the `InvalidArgument` status for an empty name, then requires `SMOKE OK` and that the port was released.
