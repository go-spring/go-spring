# starter-grpc-server Example

One configured instance, assembled through the `Driver` bean its `driver` key names.
The starter registers no service, so the driver installs the application's interceptor and
registers its services.

## Features

- **gRPC call**: `Echo` round-trip, request message returned as-is
- **Interceptor**: the application's own unary interceptor requires `x-app` metadata
- **Metadata**: client sends `x-app`, server returns `x-handler`
- **Health check**: the application mounts the standard `grpc_health_v1` service

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/example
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
