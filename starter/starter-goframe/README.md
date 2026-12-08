# starter-goframe

[English](README.md) | [中文](README_CN.md)

`starter-goframe` adapts the [gogf/gf](https://github.com/gogf/gf) (goframe) servers to the Go-Spring
server lifecycle. It is a component, not a leaf starter: it declares no `init()`, registers no bean,
ships no middleware and installs no log bridge or service registry. The application builds the server
with the sub-package's `NewServer`, passing the `ServiceRegister` that binds its handlers, and exports
the resulting `gs.Server` itself.

goframe exposes several transports, so the module ships **four independent sub-packages**; import only
the one you need:

| Sub-package | goframe server | Config prefix | Hook |
| --- | --- | --- | --- |
| `go-spring.org/starter-goframe/http` | `*ghttp.Server` | `spring.goframe.http.server` | `ServiceRegister func(*ghttp.RouterGroup)` |
| `go-spring.org/starter-goframe/grpc` | `grpcx.GrpcServer` | `spring.goframe.grpc.server` | `ServiceRegister func(grpc.ServiceRegistrar)` |
| `go-spring.org/starter-goframe/tcp` | `*gtcp.Server` | `spring.goframe.tcp.server` | `ServiceRegister func(*gtcp.Server)` |
| `go-spring.org/starter-goframe/ws` | `*ghttp.Server` (WebSocket upgrade) | `spring.goframe.ws.server` | `ServiceRegister func(*ghttp.Server)` |

```go
import StarterGoFrameHTTP "go-spring.org/starter-goframe/http"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.http.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.http.server.addr"))
}

// NewServer builds the server from ${spring.goframe.http.server} and binds routes.
func NewServer(cfg StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	return StarterGoFrameHTTP.NewServer(cfg, register)
}

// register binds routes inside goframe's response-wrapping router group.
func register(group *ghttp.RouterGroup) {
	group.ALL("/hello", func(r *ghttp.Request) { r.Response.Writeln("Hello World!") })
}
```

The other three sub-packages follow the same shape; see their `example/` directories.

## Configuration

Only `addr` is required; the server bean exists only when it is set. There is no `enabled` key.

### `spring.goframe.http.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

### `spring.goframe.grpc.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Service name |

### `spring.goframe.tcp.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

### `spring.goframe.ws.server`

| Key | Default | Description |
| --- | --- | --- |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

## Lifecycle

`http`/`ws`/`grpc` call goframe's non-blocking `Start()` after the readiness signal and `Shutdown()`
/ `Stop()` on `Stop`; `tcp` runs goframe's blocking `Run()` in a goroutine and closes the listener on
`Stop`.

## What lives in the application

Recovery, tracing, metrics, CORS, auth, health routes, governance, the glog bridge and gsvc/etcd
registration are not built in. Add middleware inside the `ServiceRegister`, and set `gsvc.SetRegistry`
natively before `NewServer` when you want discovery (ghttp/grpcx snapshot it at construction).
