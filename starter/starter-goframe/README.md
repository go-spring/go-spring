# starter-goframe

[English](README.md) | [中文](README_CN.md)

Runs GoFrame's four server families inside a Go-Spring application. Each
sub-package is its own starter with its own key family. Unlike go-zero, GoFrame
supports independent servers in one process, so every family accepts multiple
named entries:

| Sub-package | Key family | Native server | Configuration | Code seam |
| --- | --- | --- | --- | --- |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `addr`, `name`, `driver` | `Driver` bean (native `*ghttp.Server`) |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `addr`, `name`, `driver` | `Driver` bean (native `grpc.ServiceRegistrar`), native `grpc.ServerOption`s handed to `NewServer` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `addr`, `name`, `driver` | `Driver` bean (native `*gtcp.Server`) |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server` (WebSocket) | `addr`, `name`, `driver` | `Driver` bean (native `*ghttp.Server`) |

The split is the point:

- **The starter binds the endpoint and identity only.** `addr` is required;
  `name` is the native server/service name. There are no parallel Go-Spring
  keys for timeouts, TLS, interceptor chains or any other native field.
- **Native code stays native.** TLS for `http`/`ws` is `EnableHTTPS`, set on the
  server the `Driver` receives. gRPC credentials and interceptors are
  `grpc.ServerOption`s the driver hands to `NewServer`. A raw TCP handler is bound
  with `SetHandler`.
- **One code seam assembles the application.** Every sub-package registers a
  `DefaultDriver` — `NewServer` on `Config`, nothing mounted — and the
  application's `Driver` bean builds on it; the entry's `driver` key names it.
- **Entries are not flattened.** GoFrame supports independent servers per
  process, so `spring.goframe-http.api` and `spring.goframe-http.admin` are two
  servers, not one. Entries of different families share no namespace.

## Quick start

http:

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

type apiDriver struct{ repo *Repo }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/greet", func(r *ghttp.Request) { r.Response.Write(d.repo.Greet()) })
	})
	return s, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterGoFrameHTTP.Driver { return &apiDriver{repo} }).Name("api")
}
```

```properties
spring.goframe-http.api.addr=127.0.0.1:8000
spring.goframe-http.api.driver=api
```

grpc:

```go
import (
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
)

type apiDriver struct{ provider *GreetProvider }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	s, err := StarterGoFrameGRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServer(s.GRPC(), d.provider)
	return s, nil
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoFrameGRPC.Driver { return &apiDriver{provider} }).Name("api")
}
```

```properties
spring.goframe-grpc.api.addr=127.0.0.1:8001
spring.goframe-grpc.api.driver=api
```

## Configuration

All four families bind the same keys under their own prefix.

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-<proto>.default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses. Set it once in a baseline instead of on every entry |
| `spring.goframe-<proto>.<name>.addr` | — (required) | Listen `host:port`. |
| `spring.goframe-<proto>.<name>.name` | `goframe` | Native server/service name. For `http` and `ws` it must be unique among the process's goframe HTTP servers. |
| `spring.goframe-<proto>.<name>.driver` | `spring.goframe-<proto>.default-driver` | Name of the `Driver` bean. Empty means the single such bean in the container — an error once several exist. |

`<proto>` is `http`, `grpc`, `tcp` or `ws`. The entry's server bean is named
`<family>.<name>`, for example `goframe-http.api`. The family prefix is
deliberate: a process may run `http.api` and `tcp.api`, and bare instance names
would collide.

## Examples

Every example is its own module, self-asserts with a real client and prints
`SMOKE OK`. All but the two `naming-etcd` examples need no external service.

| Directory | What it shows |
| --- | --- |
| [`http/examples/basic`](http/examples/basic/) | one server, an injected `Driver`, the native response-envelope middleware and a standard controller bound with `group.Bind` + `g.Meta` |
| [`http/examples/middleware`](http/examples/middleware/) | application middleware for request IDs and CORS, plus ghttp's native recovery turning a panic into a 500 without stopping the server |
| [`http/examples/naming-etcd`](http/examples/naming-etcd/) | the server registered in etcd by `name` (`gsvc.SetRegistry` before construction) and reached by a `g.Client().Discovery` request whose URL host is the service name; shutdown deregisters (needs docker: etcd) |
| [`http/examples/tls`](http/examples/tls/) | HTTPS enabled by native `EnableHTTPS` in the `Driver`; a plaintext request is refused and a wrong-CA client fails the handshake |
| [`http/examples/validation`](http/examples/validation/) | `v`-tag validation in a typed handler; invalid requests are rejected before the business code |
| [`http/examples/observability`](http/examples/observability/) | ghttp's native request metrics exported through `otelmetric`/Prometheus, and its native tracing exported to stdout |
| [`grpc/examples/basic`](grpc/examples/basic/) | two entries, each built by its own named `Driver`, including a business error status |
| [`grpc/examples/tls`](grpc/examples/tls/) | TLS credentials as a native `grpc.ServerOption` handed to `NewServer` by the `Driver`; a plaintext call is rejected |
| [`grpc/examples/stream`](grpc/examples/stream/) | server-streaming and bidirectional-streaming RPCs registered on `Server.GRPC()` |
| [`grpc/examples/observability`](grpc/examples/observability/) | grpcx's native tracing interceptors exporting the server span to stdout, fully offline |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | two instances registered under one service name in etcd; shutdown deregisters them (needs docker: etcd) |
| [`tcp/examples/basic`](tcp/examples/basic/) | a line-echo handler bound with `SetHandler`, including a business error reply |
| [`ws/examples/basic`](ws/examples/basic/) | a WebSocket echo handler bound on `Server.WS()` |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP and gRPC in one process: one shared `Greeter` bean behind both protocols, verified with real HTTP and gRPC clients |

## Building the server

Each sub-package exports the same seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

It is called once per entry with that entry's name and `Config`, and returns the
server ready to serve. The starter registers the bundled `DefaultDriver` —
`NewServer` on `Config`, nothing mounted — unconditionally, and the application
contributes its own `Driver` bean; the entry's `driver` key selects it, or the
family-level `default-driver` does once for every entry. Because the driver is a
bean, it injects whatever the routes or services need. Two shapes:

- **One Driver for every entry.** Same assembly on each server (`grpc/examples/naming-etcd`);
  differences live in `Config`. Name the bean in `default-driver`.
- **One Driver per entry.** Servers with different routes or services
  (`grpc/examples/basic`); each entry names its own bean with `driver`.

A driver never branches on the name it is handed — `scripts/check-driver-name.sh`
rejects it. Native options are work inside the driver: TLS for `http`/`ws` is
`EnableHTTPS` on the engine, gRPC credentials and interceptors are
`grpc.ServerOption`s passed to `NewServer(name, c, opts...)`. The starter itself
registers no route, service, handler or middleware; a server left on
`DefaultDriver` serves nothing of the application's.

## Lifecycle

A bad address or an error from the `Driver` fails at construction. `Run` starts every server after the readiness signal. `http`,
`ws` and `grpc` use goframe's non-blocking start and drain through the native
shutdown on `Stop`; `tcp` runs the blocking accept loop in a goroutine and
closes its listener on `Stop`.

## Limits worth knowing

- **`name` is a process-wide key for `http` and `ws`.** Both build
  `*ghttp.Server`, which goframe keeps in one named registry. Two entries
  sharing a name — even one `http` and one `ws` — are the same server.
- **The response envelope is the application's.** The starter wraps nothing.
  `ghttp.MiddlewareHandlerResponse` is a choice the `Driver` makes.
- **No service registration is built in.** `grpcx`/`ghttp` snapshot `gsvc`'s
  registry when the server is constructed; call `gsvc.SetRegistry` before
  construction to register (`grpc/examples/naming-etcd`,
  `http/examples/naming-etcd`). `gtcp` has no integration at all: the
  application registers and deregisters by hand around Run and Stop.
- **Raw TCP shutdown closes the listener only.** Established connections stay
  open until the handler returns and closes its `*gtcp.Conn`.
- **gRPC keeps dual shutdown paths.** grpcx installs its own gproc shutdown
  handler; Go-Spring still decides when shutdown begins, and `GracefulStop` is
  safe to call twice.
