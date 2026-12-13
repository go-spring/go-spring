# starter-thrift Example

One configured instance whose processor is bound by a single `RegisterFunc` bean. The bean
receives the instance name and calls `Server.SetProcessor` with the application's own
processor — here, the generated `EchoServiceProcessor` wrapped in a logging decorator. A
single `RegisterFunc` bean serves the only instance, so the entry needs no `register-func`
key.

## Features

- **Thrift call**: `Echo` round-trip, request message returned as-is
- **`RegisterFunc`**: the bean binds the processor on `Server.SetProcessor`; no bean means no
  server
- **Processor decorator**: the application's own `loggingProcessor` counts one hit per RPC
- **Wire settings**: compact protocol + framed transport, matched by the client

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-thrift/example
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
