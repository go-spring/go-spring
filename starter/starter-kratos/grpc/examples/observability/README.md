# starter-kratos/grpc observability example

[English](README.md) | [中文](README_CN.md)

## What it teaches

OpenTelemetry through kratos' native `tracing` and `metrics` middleware, installed on the transport server inside the `Server` bean (`Instance.GRPC.Use`). The tracer provider writes spans to an in-memory exporter and a manual metric reader collects the counter; both are OTel globals set before the app starts, so the example is fully offline.

## Configuration

```properties

spring.kratos-grpc.api.addr=127.0.0.1:18131
spring.kratos-grpc.api.name=kratos-observability
```

## Manual testing

```bash
grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18131 example.v1.Greeter/Greet
```

`smoke.Run` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the server on 18131; the self-test sends a `traceparent`, then reads back a server span under the caller's trace id and sums the request counter from the manual reader. Requires a zero exit and a released port.
