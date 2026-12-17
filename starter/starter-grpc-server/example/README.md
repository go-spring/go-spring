# starter-grpc-server Example

One configured instance built by an application `Driver` bean: it calls the bundled
`DefaultDriver` for the standard assembly, then registers its services on `Server.GRPC()`,
the same `grpc.ServiceRegistrar` a native gRPC server exposes. The entry names the bean
through `driver=api` — the bundled default is registered beside it, so an empty key would be
ambiguous.

## Features

- **gRPC call**: `Echo` round-trip, request message returned as-is
- **`Driver`**: the bean builds on `DefaultDriver` and registers the business service and
  the standard `grpc_health_v1` service on `Server.GRPC()`
- **Metadata**: the handler requires incoming `x-app` metadata and returns `x-handler`
- **Health check**: the application mounts `grpc_health_v1` and reports `SERVING`
- **Nothing registered by the starter**: an entry left on the bundled `DefaultDriver` serves
  no service at all; everything served here is the application's

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-grpc-server/example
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
