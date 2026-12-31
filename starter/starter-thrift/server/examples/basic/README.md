# starter-thrift Example

[English](README.md) | [中文](README_CN.md)

One configured instance built by an application `Server` bean: it calls `NewInstance` for the
standard assembly, then sets `Instance.Processor` to the application's own — here, the
generated `EchoServiceProcessor` wrapped in a logging decorator. An entry without a `Server`
bean of its own fails construction, and an instance left with no processor refuses to serve.

## Features

- **Thrift call**: `Echo` round-trip, request message returned as-is
- **`Server`**: the bean builds on `NewInstance` and binds the processor on
  `Instance.Processor`; the starter itself binds nothing
- **Bean named after the entry**: `spring.thrift.api` is served by the `Server` bean named
  `api`
- **Processor decorator**: the application's own `loggingProcessor` counts one hit per RPC
- **Wire settings**: compact protocol + framed transport, matched by the client

## Configuration

`conf/app.properties`:

```properties
spring.thrift.api.addr=127.0.0.1:9292
spring.thrift.api.protocol=compact
spring.thrift.api.transport=framed
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-thrift/server/examples/basic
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
