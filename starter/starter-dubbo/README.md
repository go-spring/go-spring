# starter-dubbo

[English](README.md) | [中文](README_CN.md)

`starter-dubbo` adapts a dubbo-go server to the Go-Spring server lifecycle. It is a
component, not a leaf starter: it declares no `init()`, registers no bean and ships no
registry, consumer, metrics, tracing, logger bridge or governance. The application builds
the server with `StarterDubbo.NewServer`, passing the `ServiceRegister` that exports its
services plus any native dubbo-go options, and exports the resulting `gs.Server` itself.

```go
import (
	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/registry"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.dubbo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.dubbo.server.addr"))
}

// NewServer builds the server from ${spring.dubbo.server} and registers services.
func NewServer(cfg StarterDubbo.Config) (*StarterDubbo.Server, error) {
	return StarterDubbo.NewServer(cfg, register,
		dubbo.WithRegistry(registry.WithNacos(), registry.WithAddress("127.0.0.1:8848")),
	)
}

// register owns the application's services.
func register(svr *server.Server) error {
	return greet.RegisterGreetServiceHandler(svr, &GreetProvider{})
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.dubbo.server.addr` | — (required) | Listen address `host:port`; the server only starts when it is set |
| `spring.dubbo.server.name` | `go-spring` | dubbo application name |
| `spring.dubbo.server.protocol` | `tri` | dubbo protocol: `tri`, `dubbo`, `jsonrpc` or `rest` |

## Lifecycle

`NewServer` builds the dubbo-go instance (the protocol bound to `addr`), creates the
server and applies the `ServiceRegister` at construction, so a bad address or a failing
registration fails startup. `Run` serves after the readiness signal; `Stop` makes `Run`
return so Go-Spring can finish its shutdown sequence.

## What lives in the application

Registries, config centers, metadata reports, metrics, tracing, graceful-shutdown tuning,
filters, the dubbo-go logger and governance (rate limiting, fault injection) are not built
in. Pass them as `dubbo.InstanceOption` to `NewServer`, or add them inside the
`ServiceRegister`.
