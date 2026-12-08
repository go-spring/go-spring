# starter-thrift Example

The application exports the server itself and binds its processor (the generated one wrapped
by the application's own logging decorator) through `StarterThrift.NewServer`.

## Features

- **Thrift call**: `Echo` round-trip, request message returned as-is
- **Processor decorator**: the application's own `loggingProcessor` counts one hit per RPC
- **Wire settings**: compact protocol + framed transport, matched by the client

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/example
go run . -manual
```

Terminal 2, run verification commands with any Thrift client speaking compact
protocol over framed transport against `localhost:9292`, method `EchoService::echo`.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
