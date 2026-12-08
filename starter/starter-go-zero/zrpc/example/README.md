# starter-go-zero/zrpc Example

The application exports the server itself and registers its services through
the `ServiceRegister` passed to `StarterGoZeroZRPC.NewServer`.

## Features

- **gRPC Health Check**: registers the standard `grpc_health_v1` service and verifies the `SERVING` status

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter-go-zero/zrpc/example
go run . -manual
```

Terminal 2, run the verification command:
```bash
grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}
```

Press `Ctrl+C` to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
