# starter-kratos

[English](README.md) | [中文](README_CN.md)


`starter-kratos` turns each `${spring.kratos.<name>}` entry into one kratos server bean exported as a
`gs.Server`. Every sub-package is its own starter with its own key family, Config and `Driver`; the
starter mounts no route and registers no service — a `Driver` owns the whole assembly. The bundled
`DefaultDriver` is the standard assembly: a bare native server built from the entry's config.

| Sub-package | Key family | Native server | ADD shape | REPLACE shape |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | register services on `Server.GRPC()` | `Config.ServerOptions` + your app `kratos.Option` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | register services on `Server.HTTP()` | `Config.ServerOptions` + your app `kratos.Option` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | register services on `Server.WS()` | `Config.ServerOptions` + your app `kratos.Option` |

kratos exposes several transports that are, in practice, independent servers (each its own listener and port); pick the sub-packages you need.

The `driver` key of an instance names the `Driver` bean that assembles it (`spring.<family>.<name>.driver`).

```go
import StarterKratosHTTP "go-spring.org/starter-kratos/http"

type apiDriver struct {
	StarterKratosHTTP "go-spring.org/starter-kratos/http".DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP "go-spring.org/starter-kratos/http".Config) (*StarterKratosHTTP "go-spring.org/starter-kratos/http".Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.HTTP().HandlePrefix("/hello", hello)
	return svr, nil
}

func init() {
	gs.Provide(func() StarterKratosHTTP "go-spring.org/starter-kratos/http".Driver { return apiDriver{} }).Name("apiDriver")
}
```

## Configuration

Only `addr` is required; the server bean exists only when it is set. There is no `enabled` key.

### `spring.kratos-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.kratos-http.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `kratos-http` | kratos app name |
| `network` | | Listen network; empty means kratos' default |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.kratos-grpc.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `kratos-grpc` | kratos app name |
| `network` | | Listen network; empty means kratos' default |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.kratos-ws.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `kratos-ws` | kratos app name |
| `network` | | Listen network; empty means the transport's default |
| `path` | `/` | WebSocket upgrade path |

WebSocket frames are binary and symmetric on the wire:
`<4-byte little-endian uint32 messageType><JSON payload>`; see `ws/server.go` for why binary mode
is used and why kratos-transport is pinned to `v1.3.1`.

## Lifecycle

The Driver builds the native transport server and the `kratos.App` at construction; `Run` calls
`app.Run()` after the readiness signal and `Stop` closes the App through `app.Stop()`.

## What lives in the application

Recovery, tracing, metrics, access logging, request IDs, the kratos log bridge, service
registration (etcd or any other `registry.Registrar`) and governance are not built in. Pass them as
your `kratos.Option` in the Driver, or set them on the transport server inside the Driver.
