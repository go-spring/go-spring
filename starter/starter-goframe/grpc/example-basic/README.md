# starter-goframe/grpc Example

Two goframe gRPC instances in one process, served by one `RegisterFunc` bean. The bean receives
the instance name and registers the service on `Server.GRPC()`; the starter builds the
`grpcx` server and owns the listener. Because one bean serves both entries, neither entry needs
a `register-func` key.

## Features

- **Two instances**: `api` on `:8001` and `admin` on `:8011`, each with its own `addr` and
  `name`
- **One `RegisterFunc`, name dispatch**: the bean prefixes the echo with `admin:` for the
  `admin` instance and leaves `api` unprefixed
- **Service registration**: `echo.RegisterEchoServiceServer` goes on `Server.GRPC()`, the same
  registrar a native gRPC server exposes
- **Business error**: echoing `fail` answers `codes.InvalidArgument` / `echo refused`, and the caller
  reads the same status back
- **Graceful shutdown**: after `gs.RunSmoke` returns, the example dials both ports and fails unless
  they are closed

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-goframe/grpc/example-basic
go run . -manual
```

Terminal 2:
```bash
# api: echo
grpcurl -plaintext -d '{"message":"hello"}' localhost:8001 echo.EchoService/Echo
# -> {"message":"hello"}

# business error
grpcurl -plaintext -d '{"message":"fail"}' localhost:8001 echo.EchoService/Echo
# -> ERROR: Code: InvalidArgument ... echo refused

# admin: different address and name-dispatched prefix
grpcurl -plaintext -d '{"message":"hello"}' localhost:8011 echo.EchoService/Echo
# -> {"message":"admin:hello"}
```

Press Ctrl+C to stop; the example then checks both listeners are closed.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
