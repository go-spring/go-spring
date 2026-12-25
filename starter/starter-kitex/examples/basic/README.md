# starter-kitex Example

One Kitex server configured under `spring.kitex`. The starter registers no
service and installs no middleware: the application contributes one
`Server` bean, named `kitex`, that registers the service and installs a native server
middleware and the TTHeader meta handler. There is no registry and no docker; the client
connects to `host:port` directly.

## Features

- **One server**: listens on `:8888` with service name `echo-api`
- **Injected `Server`**: `Greeter` is a Go-Spring bean injected into the
  `Server` constructor and into the handler it registers, so the
  configured word reaches the response
- **Native options**: `Build` passes `server.WithMiddleware(countingServerMW)` and the
  TTHeader meta handler to `NewInstance`, which appends them after the configured options
- **Bean named `kitex`**: there is one server per process, and the process must
  have exactly one `Server` bean under that name; without it the process fails
  validation
- **Server middleware**: `countingServerMW` is installed with the native
  `server.WithMiddleware` and runs around every handler call
- **Client middleware**: `countingClientMW` is installed with the native
  `client.WithMiddleware` and runs around every call of the client
- **Business error**: the `fail` request answers
  `kerrors.NewBizStatusError(12001, ...)`; the client reads it back with
  `kerrors.FromBizStatusError`. Kitex carries the code over TTHeader, so both
  sides install `transmeta` handlers
- **Graceful stop**: the example exits through `smoke.Main`; `check.sh`
  asserts the listener is released afterwards
- **Thrift stubs**: `idl/echo.thrift` is compiled into `kitex_gen/` by
  `scripts/gen-code.sh`; the generated code is part of this example, not of
  the starter

## Configuration

`conf/app.properties`:

```properties
spring.kitex.addr=:8888
spring.kitex.name=echo-api
spring.kitex.compatible-unary-middleware=true
```

`compatible-unary-middleware` is enabled because the starter builds the native
server itself instead of calling the generated `NewServer`, which adds it
normally.

## Manual Testing

Terminal 1, start the service and keep it running:

```bash
cd starter/starter-kitex/examples/basic
go run . -manual
```

The server listens on `:8888`. Call it with generated Kitex client code; a
greeting request returns `Hello, <message>`, while `fail` returns business code
`12001`. Press `Ctrl+C` to stop the service.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example; the example self-asserts the server,
both middlewares and the business error, prints `SMOKE OK`, and exits non-zero
on failure. The script then asserts the port was released. No external service
is needed.

## Regenerating the Thrift stubs

After editing `idl/echo.thrift`:

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```
