# starter-kratos

[English](README.md) | [中文](README_CN.md)

`starter-kratos` turns each `${spring.kratos-<proto>.<name>}` entry into one kratos server bean
exported as a `gs.Server`. Every sub-package is its own starter with its own key family and
Config: the starter owns the server lifecycle and builds the native transport together with the
`kratos.App`, while the application supplies a `RegisterFunc` bean that registers its
routes/services on the native object. All three sub-packages also expose an `OptionsFunc`
returning `[]kratos.Option`, appended to the `kratos.App` at construction. Without a
`RegisterFunc` bean the starter creates no server.

| Sub-package | Key family | Native server | `RegisterFunc` accessor | `OptionsFunc` |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `s.GRPC()` | `[]kratos.Option` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `s.HTTP()` | `[]kratos.Option` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `s.WS()` | `[]kratos.Option` |

kratos exposes several transports that are, in practice, independent servers (each its own
listener and port); pick the sub-packages you need. A single `RegisterFunc` bean of a
sub-package's type serves every instance of that family; dispatch on the `name` it is handed.
The entry's `register-func` key names the bean an instance uses; empty means the single bean.

```go
import StarterKratosHTTP "go-spring.org/starter-kratos/http"

func init() {
	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(name string, s *StarterKratosHTTP.Server) error {
			s.HTTP().HandlePrefix("/hello", hello)
			return nil
		}
	})
}
```

```properties
spring.kratos-http.api.addr=:8000
```

## Configuration

Only `addr` is required; the server bean exists only when it is set and a `RegisterFunc` bean
is present. There is no `enabled` key.

### `spring.kratos-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that registers this instance's routes/services. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `kratos-http` | kratos app name |
| `network` | | Listen network; empty means kratos' default |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that registers this instance's services. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `kratos-grpc` | kratos app name |
| `network` | | Listen network; empty means kratos' default |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that registers this instance's handlers. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `kratos-ws` | kratos app name |
| `network` | | Listen network; empty means the transport's default |
| `path` | `/` | WebSocket upgrade path |

WebSocket frames are binary and symmetric on the wire:
`<4-byte little-endian uint32 messageType><JSON payload>`; see `ws/server.go` for why binary mode
is used and why kratos-transport is pinned to `v1.3.1`.

## Registering routes and services

`RegisterFunc` receives the live `*Server` and registers on the native transport through its
accessor: services on `s.GRPC()`, routes/services on `s.HTTP()`, message handlers on `s.WS()`.
The transport options from `Config` (address, network, timeout, path) are already applied and
stay owned by the starter.

Options that must exist when the `kratos.App` is built — a `kratos.Registrar`, global
middleware and the like — belong to `OptionsFunc`, not `RegisterFunc`. The starter registers a
no-op default; an application bean of the same type replaces it (`OnMissingBean`):

```go
gs.Provide(func() StarterKratosGRPC.OptionsFunc {
	return func(c StarterKratosGRPC.Config) ([]kratos.Option, error) {
		return []kratos.Option{kratos.Registrar(reg)}, nil
	}
})
```

An error from `OptionsFunc` stops construction.

## Lifecycle

`NewServer` builds the native transport and the `kratos.App`, including the `OptionsFunc`
options. `Run` starts `app.Run()` after the readiness signal; `Stop` signals `Run`, which tears
the App down with `app.Stop()`.

## What lives in the application

Recovery, tracing, metrics, access logging, request IDs, the kratos log bridge, service
registration (etcd or any other `registry.Registrar`) and governance are not built in. Pass app
options as `kratos.Option` in your `OptionsFunc`, and mount routes/services or set transport
options on the native server inside your `RegisterFunc`.
