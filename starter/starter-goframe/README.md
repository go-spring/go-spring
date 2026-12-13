# starter-goframe

[English](README.md) | [中文](README_CN.md)

`starter-goframe` turns each `${spring.goframe-<proto>.<name>}` entry into one goframe server bean
exported as a `gs.Server`. Every sub-package is its own starter with its own key family and
Config: the starter owns the server lifecycle and builds the native server, while the
application supplies a `RegisterFunc` bean that mounts its routes/services/handlers on the
native object. Only the `grpc` sub-package also exposes an `OptionsFunc`, returning
`[]grpc.ServerOption` that are appended to the grpcx server config at construction. Without a
`RegisterFunc` bean the starter creates no server.

| Sub-package | Key family | Native server | `RegisterFunc` accessor | `OptionsFunc` |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `s.GRPC()` | `[]grpc.ServerOption` |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `s.HTTP()` | — |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `s.TCP()` | — |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server` (WebSocket) | `s.WS()` | — |

A single `RegisterFunc` bean of a sub-package's type serves every instance of that family;
dispatch on the `name` it is handed. The entry's `register-func` key names the bean an instance
uses; empty means the single bean.

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
		return func(name string, s *StarterGoFrameHTTP.Server) error {
			// The response envelope is the application's own middleware.
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.Middleware(ghttp.MiddlewareHandlerResponse)
				group.ALL("/hello", hello)
			})
			return nil
		}
	})
}
```

```properties
spring.goframe-http.api.addr=:8000
```

## Configuration

Only `addr` is required; the server bean exists only when it is set and a `RegisterFunc` bean is
present. There is no `enabled` key. For `http` and `ws`, `name` must differ per instance: goframe
keys its `*ghttp.Server` by name, so two instances sharing a name are the same server.

### `spring.goframe-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that mounts this instance's routes. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

### `spring.goframe-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that registers this instance's services. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Service name |

### `spring.goframe-tcp.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that binds this instance's handler. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

### `spring.goframe-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that registers this instance's handlers. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

## Registering routes and services

`RegisterFunc` receives the live `*Server` and mounts on the native object: route groups and
middleware on `s.HTTP()`, services on `s.GRPC()`, the handler on `s.TCP()`, upgrade routes on
`s.WS()`. The address and name from `Config` are already applied and stay owned by the starter.

For `grpc`, interceptors and other options that must exist when the server is built belong to
`OptionsFunc`, not `RegisterFunc`. The starter registers a no-op default; an application bean of
the same type replaces it (`OnMissingBean`), and an error stops construction:

```go
gs.Provide(func() StarterGoFrameGRPC.OptionsFunc {
	return func(c StarterGoFrameGRPC.Config) ([]grpc.ServerOption, error) {
		return []grpc.ServerOption{grpc.ChainUnaryInterceptor(loggingInterceptor)}, nil
	}
})
```

## Lifecycle

`http`/`ws`/`grpc` call goframe's non-blocking `Start()` after the readiness signal and `Shutdown()`
/ `Stop()` on `Stop`; `tcp` runs goframe's blocking `Run()` in a goroutine and closes the listener on
`Stop`.

## Examples

| Directory | What it shows |
| --- | --- |
| [`http/example-basic`](http/example-basic/) | two HTTP instances served by one `RegisterFunc` that dispatches on the name; response-envelope middleware, a typed handler, an error status, and closed listeners after shutdown |
| [`http/example-tls`](http/example-tls/) | a `RegisterFunc` serving TLS only (`EnableHTTPS` / `SetHTTPSAddr` / `SetTLSConfig`); starts with generated certificates; asserts a trusted client succeeds, a plaintext request is refused, and a wrong-CA client fails the handshake |
| [`http/example-validation`](http/example-validation/) | `v`-tag validation in a typed handler: a missing required field and a non-integer value both return 400 before the handler, a valid request returns 200, and a handler-call counter proves the ordering |
| [`http/example-observability`](http/example-observability/) | ghttp's built-in request metrics and tracing; an otelmetric provider with a Prometheus exporter serves `/metrics`, the self-test scrapes it and asserts `http_server_request_total` for the route, and the stdout exporter prints the `/hello` server span |
| [`grpc/example-basic`](grpc/example-basic/) | two gRPC instances served by one `RegisterFunc` that dispatches on the name; a business error status, and closed listeners after shutdown |
| [`grpc/example-naming-etcd`](grpc/example-naming-etcd/) | two gRPC instances under one service name registered into etcd; one `RegisterFunc` dispatches by name so the caller can tell which instance answered, and shutdown deregisters them (needs docker: etcd) |
| [`grpc/example-stream`](grpc/example-stream/) | a gRPC service with server-streaming and bidirectional-streaming RPCs; the `RegisterFunc` registers it on `Server.GRPC()`, the client receives `Count(5)` in order and echoes lines over `Talk`, and the listener is closed after shutdown |
| [`tcp/example-basic`](tcp/example-basic/) | a raw-TCP `RegisterFunc` with a line handler: two-line echo on one connection and a business error reply |
| [`ws/example-basic`](ws/example-basic/) | a WebSocket `RegisterFunc`: two text frames round-tripped on one connection |

Each is its own module with `check.sh` (through `scripts/smoke/lib.sh`), `conf/app.properties` and
README pair. All self-assert inside `gs.RunSmoke`; only the etcd naming example needs docker.

## Limits worth knowing

- **`name` is a process-wide key for `http` and `ws`.** goframe keeps every `*ghttp.Server` in one
  named registry, so two `http`/`ws` entries sharing `name` are the same server, even across the two
  sub-packages. Give each instance a distinct `name`.
- **The response envelope is the application's.** The starter wraps nothing: whether a handler
  returns a bare body, a typed handler result, or an error envelope is decided by the middleware the
  `RegisterFunc` mounts (`ghttp.MiddlewareHandlerResponse` in the examples).
- **An empty `register-func` key is only unambiguous while one `RegisterFunc` bean exists.** Once
  the application contributes several, every entry must name the bean it wants; leaving the key
  empty is an ambiguity error.
- **No service registration is built in.** `grpcx`/`ghttp` snapshot `gsvc`'s registry when the server
  is constructed; to register, call `gsvc.SetRegistry` before construction. Without one, `grpcx`
  installs goframe's file resolver for clients, but registers no service.
- **raw TCP shutdown closes the listener only.** `gtcp.Server.Close` stops accepting; established
  connections stay open until the handler returns and closes its `*gtcp.Conn`, which the handler
  owns.

## What lives in the application

Recovery, CORS, auth, health routes, governance, the glog bridge and gsvc/etcd registration are not
built in. ghttp's own tracing and request-metric middleware are always installed but export nothing
until you install a global OTel/gmetric provider (see `http/example-observability`). Add other
middleware inside the `RegisterFunc`, pass grpc build-time options through `OptionsFunc`
(`goframe/grpc` only), and set `gsvc.SetRegistry` natively before the server is built when you want
discovery (ghttp/grpcx snapshot it at construction).
