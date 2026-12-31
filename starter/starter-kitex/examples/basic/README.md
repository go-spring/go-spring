# starter-kitex Basic Example

[English](README.md) | [中文](README_CN.md)

One Kitex server configured under `spring.kitex`. The starter registers no
service and installs no middleware: the application contributes one
`Server` bean, named `kitex`, that registers the service on the server the
starter builds. There is no registry and no docker; the client connects to
`host:port` directly.

## What it teaches

**One `Server` bean, one service, one call.** `Build` takes the options the
configuration produced and adds none; the service is registered on the
instance it returns. Middlewares are the
[middleware example](../middleware/)'s subject.

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

## Configuration

`conf/app.properties`:

```properties
spring.kitex.addr=127.0.0.1:8888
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

The server listens on `127.0.0.1:8888`. Call it with generated Kitex client code; an
echo request returns the message unchanged. Press `Ctrl+C` to stop the service.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example; the example self-asserts one call,
prints `SMOKE OK`, and exits non-zero on failure. The script then asserts the
port was released. No external service is needed.

## Regenerating the Thrift stubs

After editing `idl/echo.thrift`:

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./idl/gen.sh
```
