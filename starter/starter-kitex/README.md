# starter-kitex

[English](README.md) | [中文](README_CN.md)

`starter-kitex` adapts a [Kitex](https://github.com/cloudwego/kitex) server to the Go-Spring server
lifecycle. It is a component, not a leaf starter: it declares no `init()`, registers no bean and ships
no middleware. The application builds the server with `StarterKitex.NewServer`, passing the
`ServiceRegister` that binds its handlers and any native `server.Option` it wants, and exports the
resulting `gs.Server` itself.

```go
import StarterKitex "go-spring.org/starter-kitex"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kitex.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kitex.server.addr"))
}

// NewServer builds the server from ${spring.kitex.server} and binds the
// application's services.
func NewServer(cfg StarterKitex.Config) (*StarterKitex.Server, error) {
	return StarterKitex.NewServer(cfg, register)
}

// register owns the service table: wrap each generated RegisterService here.
func register(svr server.Server) error {
	return echoservice.RegisterService(svr, &EchoServiceImpl{})
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.kitex.server.addr` | — (required) | Listen address; the server only starts when it is set |
| `spring.kitex.server.name` | `kitex` | Service name advertised in the server's basic info |
| `spring.kitex.server.compatible-unary-middleware` | `false` | Enable `server.WithCompatibleMiddlewareForUnary`, which thrift-generated services expect |

## Lifecycle

`NewServer` resolves `addr`, builds the native `server.Server` and applies the `ServiceRegister` at
construction, so a bad address or a failing registration fails startup. `Run` serves after the readiness
signal (Kitex binds its listener inside `Run`, so a port conflict surfaces there); `Stop` calls the
native `Stop` and makes `Run` return.

## What lives in the application

Middleware, service registry (`server.WithRegistry`), tracing, metrics, access logs and governance are
not built in. Pass the native `server.Option` to `NewServer`, or add them inside the `ServiceRegister`.
