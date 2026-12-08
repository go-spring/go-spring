# starter-go-zero

[English](README.md) | [中文](README_CN.md)

`starter-go-zero` adapts [go-zero](https://github.com/zeromicro/go-zero) servers to the Go-Spring server
lifecycle. It is a component, not a leaf starter: it declares no `init()`, registers no bean and installs
no middleware or log bridge. The application builds the server with the package's `NewServer`, passing the
register callback that mounts its routes or services and any native `RestConf` / `RpcServerConf` tuning it
wants, and exports the resulting `gs.Server` itself.

Two packages share the module:

- `rest` (`StarterGoZeroREST`): `rest.Server`, HTTP and WebSocket
- `zrpc` (`StarterGoZeroZRPC`): `zrpc.RpcServer`, gRPC

```go
import (
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
)

func init() {
	gs.Provide(NewRestServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.rest.server.addr"))

	gs.Provide(NewZrpcServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.zrpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.zrpc.server.addr"))
}

// NewRestServer builds the HTTP server from ${spring.go-zero.rest.server} and
// mounts routes; the configure function tunes the native RestConf.
func NewRestServer(cfg StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	return StarterGoZeroREST.NewServer(cfg, handlers, func(c *rest.RestConf) {
		c.Timeout = 3000
	})
}

// NewZrpcServer builds the gRPC server from ${spring.go-zero.zrpc.server} and
// registers services; the configure function tunes the native RpcServerConf.
func NewZrpcServer(cfg StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	return StarterGoZeroZRPC.NewServer(cfg, func(s *grpc.Server) { ... })
}
```

## Configuration

### rest (`${spring.go-zero.rest.server}`)

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero.rest.server.addr` | — (required) | Listen `host:port`; an empty host listens on all interfaces; the server only starts when it is set |
| `spring.go-zero.rest.server.name` | `go-zero` | Service name |

### zrpc (`${spring.go-zero.zrpc.server}`)

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero.zrpc.server.addr` | — (required) | Listen `host:port`; the server only starts when it is set |
| `spring.go-zero.zrpc.server.name` | `go-zero` | Service name |

Everything else go-zero's `RestConf` / `RpcServerConf` carry (timeouts, CORS, middlewares, etcd publishing,
auth, TLS, telemetry, DevServer) is not bound here: set it through the `configure` function.

## Lifecycle

`NewServer` builds the native server and applies the register callback at construction, so a bad address or
a failing registration fails startup. `Run` serves after the readiness signal; go-zero binds its listener
inside `Start` and panics on a bind failure, which is its native behaviour. go-zero exposes no per-server
stop, so `Stop` runs go-zero's process-wide shutdown phase (`proc.Shutdown`), the same listeners its own
signal handler runs: every go-zero server in the process closes its listener and drains, and `Run` returns.

## What lives in the application

Tracing, metrics, logx writers, access logs, recovery, circuit breakers, rate limiting, etcd registration
and governance are not built in. Set them on the native conf through `configure`, or mount them inside the
register callback.
