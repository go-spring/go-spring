# starter-grpc/server Example

[English](README.md) | [中文](README_CN.md)

The simplest shape: one configured instance, one `Server` bean. The starter owns the listener;
the bean calls `NewInstance` for the standard assembly and registers this example's services on
`Instance.GRPC`, the same `grpc.ServiceRegistrar` a native gRPC server exposes. Nothing else is
involved — no second instance, no interceptor, no TLS.

## Features

- **gRPC call**: `Echo` round-trip, request message returned as-is
- **`Server`**: the bean builds on `NewInstance` and registers the business service and the
  standard `grpc_health_v1` service on `Instance.GRPC`
- **Bean named after the entry**: `spring.grpc.api` is served by the `Server` bean named
  `api`; an entry without a bean of its own fails construction
- **Metadata**: the handler requires incoming `x-app` metadata and returns `x-handler`
- **Health check**: the application registers `grpc_health_v1` and reports `SERVING`
- **Nothing registered by the starter**: everything served here is the application's

## Configuration

`conf/app.properties`:

```properties
spring.grpc.api.addr=127.0.0.1:9494
spring.grpc.api.max-recv-msg-size=4194304
spring.grpc.api.max-send-msg-size=4194304
spring.grpc.api.max-concurrent-streams=100
spring.grpc.api.keepalive.time=2h
spring.grpc.api.keepalive.timeout=20s
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-grpc/server/examples/basic
go run . -manual
```

Terminal 2, run verification commands:
```bash
# Echo RPC
grpcurl -plaintext -H 'x-app: go-spring' -d '{"message":"hello"}' \
  localhost:9494 EchoService/Echo
# -> {"message":"hello"}

# Health check
grpcurl -plaintext localhost:9494 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
