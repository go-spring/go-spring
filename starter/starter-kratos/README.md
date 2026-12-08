# starter-kratos

[English](README.md) | [中文](README_CN.md)

`starter-kratos` adapts the [go-kratos/kratos](https://github.com/go-kratos/kratos) transport
servers to the Go-Spring server lifecycle. It is a component, not a leaf starter: it declares no
`init()`, registers no bean, ships no middleware and installs no logger bridge or registrar. The
application builds the server with the sub-package's `NewServer`, passing the `ServiceRegister` that
binds its services, and exports the resulting `gs.Server` itself.

kratos exposes several transports that are, in practice, independent servers (each its own listener
and port). The module ships **three independent sub-packages**; pick the transports you need and
import only those:

| Sub-package | kratos server | Config prefix | Hook |
| --- | --- | --- | --- |
| `go-spring.org/starter-kratos/http` | `transport/http.Server` | `spring.kratos.http.server` | `ServiceRegister func(*http.Server) error` |
| `go-spring.org/starter-kratos/grpc` | `transport/grpc.Server` | `spring.kratos.grpc.server` | `ServiceRegister func(*grpc.Server) error` |
| `go-spring.org/starter-kratos/ws` | [`tx7do/kratos-transport`](https://github.com/tx7do/kratos-transport) `websocket.Server` | `spring.kratos.ws.server` | `ServiceRegister func(*websocket.Server) error` |

Importing `http` or `grpc` does **not** pull the WebSocket transport (and its
`github.com/tx7do/kratos-transport` dependency, pinned to `v1.3.1`) into your binary.

```go
import StarterKratosHTTP "go-spring.org/starter-kratos/http"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kratos.http.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kratos.http.server.addr"))
}

// NewServer builds the server from ${spring.kratos.http.server} and registers
// services. Extra kratos options (middleware, registrar, ...) go last.
func NewServer(cfg StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	return StarterKratosHTTP.NewServer(cfg, register, kratos.Middleware(...))
}

// register binds the application's services onto the transport server.
func register(hs *khttp.Server) error {
	return v1.RegisterGreeterHTTPServer(hs, &GreeterService{})
}
```

The other two sub-packages follow the same shape; see [contrib/go-kratos](../../../contrib/go-kratos)
for runnable examples.

## Configuration

Only `addr` is required; the server bean exists only when it is set. There is no `enabled` key.

### `spring.kratos.http.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `kratos-http` | kratos app name |
| `network` | | Listen network; empty means kratos' default |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos.grpc.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `kratos-grpc` | kratos app name |
| `network` | | Listen network; empty means kratos' default |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos.ws.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `kratos-ws` | kratos app name |
| `network` | | Listen network; empty means the transport's default |
| `path` | `/` | WebSocket upgrade path |

WebSocket frames are binary and symmetric on the wire:
`<4-byte little-endian uint32 messageType><JSON payload>`; see `ws/server.go` for why binary mode
is used and why kratos-transport is pinned to `v1.3.1`.

## Lifecycle

`NewServer` builds the native transport server and the `kratos.App` at construction; `Run` calls
`app.Run()` after the readiness signal and `Stop` closes the App through `app.Stop()`.

## What lives in the application

Recovery, tracing, metrics, access logging, request IDs, the kratos log bridge, service
registration (etcd or any other `registry.Registrar`) and governance are not built in. Pass them as
`kratos.Option` to `NewServer` or set them on the transport server inside the `ServiceRegister`.
