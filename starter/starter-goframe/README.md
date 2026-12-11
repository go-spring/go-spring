# starter-goframe

[English](README.md) | [中文](README_CN.md)


`starter-goframe` turns each `${spring.goframe-<protocol>.<name>}` entry into one goframe server bean exported as a
`gs.Server`. Every sub-package is its own starter with its own key family, Config and `Driver`; the
starter mounts no route and registers no service — a `Driver` owns the whole assembly. The bundled
`DefaultDriver` is the standard assembly: a bare native server built from the entry's config.

| Sub-package | Key family | Native server | ADD shape | REPLACE shape |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | register services on `Server.GRPC()` | `Config.GrpcServerConfig` + `grpcx.Server.New` |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | route groups and middleware on `Server.HTTP()` | build the `*ghttp.Server` yourself |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | bind the handler on `Server.TCP()` | build the `*gtcp.Server` yourself |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server` (WebSocket) | bind upgrade routes on `Server.WS()` | build the `*ghttp.Server` yourself |
The `driver` key of an instance names the `Driver` bean that assembles it (`spring.<family>.<name>.driver`).

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

type apiDriver struct {
	StarterGoFrameHTTP.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The response envelope is the application's own middleware.
	svr.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		group.ALL("/hello", hello)
	})
	return svr, nil
}

func init() {
	gs.Provide(func() StarterGoFrameHTTP.Driver { return apiDriver{} }).Name("apiDriver")
}
```

## Configuration

Only `addr` is required; the server bean exists only when it is set. There is no `enabled` key. For `http` and `ws`, `name` must differ per instance: goframe keys its `*ghttp.Server` by name, so two instances sharing a name are the same server.

### `spring.goframe-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-http.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

### `spring.goframe-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-grpc.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Service name |

### `spring.goframe-tcp.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-tcp.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

### `spring.goframe-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-ws.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address |
| `name` | `goframe` | Server name |

## Lifecycle

`http`/`ws`/`grpc` call goframe's non-blocking `Start()` after the readiness signal and `Shutdown()`
/ `Stop()` on `Stop`; `tcp` runs goframe's blocking `Run()` in a goroutine and closes the listener on
`Stop`.

## Examples

| Directory | What it shows |
| --- | --- |
| [`http/example-basic`](http/example-basic/) | two HTTP instances; both Driver shapes (ADD and REPLACE), injected Driver beans, response-envelope middleware, a typed handler, an error status, and closed listeners after shutdown |
| [`http/example-tls`](http/example-tls/) | a REPLACE Driver serving TLS only (`EnableHTTPS` / `SetHTTPSAddr` / `SetTLSConfig`); starts with generated certificates; asserts a trusted client succeeds, a plaintext request is refused, and a wrong-CA client fails the handshake |
| [`http/example-validation`](http/example-validation/) | `v`-tag validation in a typed handler: a missing required field and a non-integer value both return 400 before the handler, a valid request returns 200, and a handler-call counter proves the ordering |
| [`http/example-observability`](http/example-observability/) | ghttp's built-in request metrics and tracing; an otelmetric provider with a Prometheus exporter serves `/metrics`, the self-test scrapes it and asserts `http_server_request_total` for the route, and the stdout exporter prints the `/hello` server span |
| [`grpc/example-basic`](grpc/example-basic/) | two gRPC instances; a REPLACE Driver with a native unary interceptor, an ADD Driver, an injected settings bean, a business error status, and closed listeners after shutdown |
| [`grpc/example-naming-etcd`](grpc/example-naming-etcd/) | two gRPC instances under one service name registered into etcd; a by-name client reaches both, and shutdown deregisters them (needs docker: etcd) |
| [`grpc/example-stream`](grpc/example-stream/) | a gRPC service with server-streaming and bidirectional-streaming RPCs; an ADD Driver registers it on `Server.GRPC()`, the client receives `Count(5)` in order and echoes lines over `Talk`, and the listener is closed after shutdown |
| [`tcp/example-basic`](tcp/example-basic/) | a raw-TCP Driver with a line handler: two-line echo on one connection and a business error reply |
| [`ws/example-basic`](ws/example-basic/) | a WebSocket Driver: two text frames round-tripped on one connection |

Each is its own module with `check.sh` (through `scripts/smoke/lib.sh`), `conf/app.properties` and
README pair. All self-assert inside `gs.RunSmoke`; only the etcd naming example needs docker.

## Limits worth knowing

- **`name` is a process-wide key for `http` and `ws`.** goframe keeps every `*ghttp.Server` in one
  named registry, so two `http`/`ws` entries sharing `name` are the same server, even across the two
  sub-packages. Give each instance a distinct `name`.
- **The response envelope is the application's.** The starter wraps nothing: whether a handler
  returns a bare body, a typed handler result, or an error envelope is decided by the middleware the
  Driver mounts (`ghttp.MiddlewareHandlerResponse` in the examples).
- **An empty `driver` key is only unambiguous while `DefaultDriver` is alone.** The bundled Driver is
  registered unconditionally. Once the application contributes its own Driver bean, every entry must
  name the bean it wants; leaving the key empty is an ambiguity error.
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
middleware inside the Driver, and set `gsvc.SetRegistry` natively before the server is built when you
want discovery (ghttp/grpcx snapshot it at construction).
