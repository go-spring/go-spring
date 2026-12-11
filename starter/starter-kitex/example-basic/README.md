# starter-kitex Example

Two Kitex instances configured under `spring.kitex.api` and `spring.kitex.backup`, each assembled by
the `Driver` bean its `driver` key names. The starter registers no service and installs no middleware:
the drivers do, and this example shows both customization shapes. There is no registry and no docker;
the clients connect to `host:port` directly.

## Features

- **Two instances**: `api` listens on `:8888` with service name `echo-api`, `backup` on `:8889` with
  `echo-backup`; each entry selects its own Driver bean
- **Injected Driver bean**: `Greeter` is a Go-Spring bean injected into both Driver constructors and into
  the handler they register, so the configured word reaches the response
- **REPLACE shape** (`api`): `replaceDriver` starts from `Config.ServerOptions`, appends
  `server.WithMiddleware` and a TTHeader meta handler, builds the native server and registers the service
  on it
- **ADD shape** (`backup`): `backupDriver` embeds `DefaultDriver`, then registers the service on
  `Server.Kitex()`
- **Server middleware**: `countingServerMW` is installed with the native `server.WithMiddleware` and runs
  around every handler call
- **Client middleware**: `countingClientMW` is installed with the native `client.WithMiddleware` and runs
  around every call of the `api` client
- **Business error**: the `fail` request answers `kerrors.NewBizStatusError(12001, ...)`; the client reads
  it back with `kerrors.FromBizStatusError`. Kitex carries the code over TTHeader, so both sides install
  `transmeta` handlers
- **Graceful stop**: a spare server is started on an ephemeral port, stopped through
  `StarterKitex.Server.Stop`, and the example asserts the port no longer accepts connections
- **Thrift stubs**: `idl/echo.thrift` is compiled into `kitex_gen/` by `scripts/gen-code.sh`; the generated
  code is part of this example, not of the starter

## Configuration

`conf/app.properties` holds the two entries:

```properties
spring.kitex.api.driver=kitexReplaceDriver
spring.kitex.api.addr=:8888
spring.kitex.api.name=echo-api
spring.kitex.backup.driver=kitexBackupDriver
spring.kitex.backup.addr=:8889
spring.kitex.backup.name=echo-backup
```

`compatible-unary-middleware` is enabled for both, because the drivers build the native server themselves
instead of calling the generated `NewServer`, which adds it normally.

## Manual Testing

Terminal 1, start the services and keep them running:

```bash
cd starter/starter-kitex/example-basic
go run . -manual
```

`api` listens on `:8888`, `backup` on `:8889`. Call them with generated Kitex client code; a greeting
request returns `Hello, <message>`, while `fail` returns business code `12001`.
Press `Ctrl+C` to stop the services.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example; the example self-asserts both instances, both middlewares, the
business error and the graceful stop, and exits non-zero on failure. No external service is needed.

## Regenerating the Thrift stubs

After editing `idl/echo.thrift`:

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```
