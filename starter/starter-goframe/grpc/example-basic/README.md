# starter-goframe/grpc Example

Two goframe gRPC instances in one process. Each is assembled by the `Driver` bean its
`spring.goframe-grpc.<name>.driver` key names; the starter itself registers nothing.

## Features

- **Two instances**: `api` on `:8001` and `admin` on `:8011`, each with its own `addr`, `name` and
  `driver` — the three config keys are all overridden from their defaults
- **Two Driver shapes**: `apiDriver` REPLACEs the assembly — it starts from the entry's
  `Config.GrpcServerConfig`, appends a native unary interceptor, builds the server with
  `grpcx.Server.New` and registers the service; `adminDriver` ADDs to `DefaultDriver` and registers
  the service on `Server.GRPC()`
- **Injected Driver beans**: each Driver is constructed with a settings bean, so the api instance
  sets a tag header and the admin instance prefixes its echo
- **Native interceptor**: a `grpc.UnaryServerInterceptor` sets the `x-server-tag` response header;
  the client reads it with `grpc.Header`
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
# api: echo, with the interceptor's header
grpcurl -plaintext -d '{"message":"hello"}' localhost:8001 echo.EchoService/Echo
# -> {"message":"hello"}

# business error
grpcurl -plaintext -d '{"message":"fail"}' localhost:8001 echo.EchoService/Echo
# -> ERROR: Code: InvalidArgument ... echo refused

# admin: different driver and prefix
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
