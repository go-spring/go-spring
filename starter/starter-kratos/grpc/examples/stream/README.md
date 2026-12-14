# starter-kratos/grpc stream example

[English](README.md) | [中文](README_CN.md)

## What it teaches

All three gRPC streaming shapes on one kratos server: server-streaming (`Feed`), client-streaming (`Collect`) and bidirectional (`Chat`). The service is a hand-written `grpc.ServiceDesc`, so no protoc step is needed; the client drives raw `grpc.ClientConn.NewStream`.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18121
spring.kratos-grpc.api.name=kratos-stream
spring.kratos-grpc.api.register-func=apiRegister
```

## Manual testing

```bash
grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18121 stream.Echo/Feed
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the server on 18121; the self-test drives each streaming shape with a raw gRPC stream and asserts the exact message sequences. Requires `SMOKE OK` and a released port.
