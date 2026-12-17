# starter-thrift Example

One configured instance built by an application `Driver` bean: it calls the bundled
`DefaultDriver` for the standard assembly, then calls `Server.SetProcessor` with the
application's own processor — here, the generated `EchoServiceProcessor` wrapped in a
logging decorator. The entry names the bean through `driver=api`; a server left on the
bundled default binds no processor and refuses to serve.

## Features

- **Thrift call**: `Echo` round-trip, request message returned as-is
- **`Driver`**: the bean builds on `DefaultDriver` and binds the processor on
  `Server.SetProcessor`; the starter itself binds nothing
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
