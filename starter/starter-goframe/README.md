# starter-goframe

[English](README.md) | [中文](README_CN.md)

Runs GoFrame's four server families inside a Go-Spring application. Each
sub-package is its own starter with its own key family. GoFrame supports
independent servers in one process, so every family accepts multiple named
entries:

| Sub-package | Key family | Native server | Configuration | Code seam |
| --- | --- | --- | --- | --- |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `addr`, `name` | `Server` bean (native `*ghttp.Server` on `Instance.HTTP`) |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `addr`, `name` | `Server` bean (native `grpc.ServiceRegistrar` on `Instance.GRPC`), native `grpc.ServerOption`s handed to `NewInstance` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `addr`, `name` | `Server` bean (native `*gtcp.Server` on `Instance.TCP`) |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server` (WebSocket) | `addr`, `name` | `Server` bean (native `*ghttp.Server` on `Instance.WS`) |

The starter binds the endpoint and the identity only. `addr` is required, and
`name` is the native server or service name. There are no parallel Go-Spring
keys for timeouts, TLS, interceptor chains or any other native field: TLS for
`http`/`ws` is `EnableHTTPS`, set on the server the application's `Server` bean
builds; gRPC credentials and interceptors are `grpc.ServerOption`s the bean hands
to `NewInstance`; a raw TCP handler is bound with `SetHandler`. Entries are not
flattened either: `spring.goframe-http.api` and `spring.goframe-http.admin` are
two servers, and entries of different families share no namespace.

## Quick start

http:

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

type apiServer struct{ repo *Repo }

func (s *apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config, runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	instance, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/greet", func(r *ghttp.Request) { r.Response.Write(s.repo.Greet()) })
	})
	return instance, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterGoFrameHTTP.Server { return &apiServer{repo} }).Name("api")
}
```

```properties
spring.goframe-http.api.addr=127.0.0.1:8000
```

grpc:

```go
import (
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
)

type apiServer struct{ provider *GreetProvider }

func (s *apiServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config, runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	instance, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServer(instance.GRPC, s.provider)
	return instance, nil
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoFrameGRPC.Server { return &apiServer{provider} }).Name("api")
}
```

```properties
spring.goframe-grpc.api.addr=127.0.0.1:8001
```

## Configuration

All four families bind the same keys under their own prefix.

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-<proto>.<name>.addr` | — (required) | listen `host:port` |
| `spring.goframe-<proto>.<name>.name` | `<family>.<entry>` for `http`/`ws`; `goframe-<proto>` for `grpc`/`tcp` | native server/service name. For `http`/`ws` an unset name derives `<family>.<entry>`, unique per entry; an explicit name must be unique among the process's goframe HTTP servers |

`<proto>` is `http`, `grpc`, `tcp` or `ws`. The application's `Server` bean is
named `<name>`, and the entry's `gs.Server` bean is named `<family>.<name>`,
for example `goframe-http.api`. The family prefix keeps an `http.api` server
bean distinct from a `tcp.api` server bean in the same process.

## Building the server

Each sub-package exports the same seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with that entry's name and `Config`, and returns the
server ready to serve; the starter wraps it as the entry's `ServerStarter`,
which owns the lifecycle. Every entry `spring.goframe-<proto>.<name>` requires
exactly one `Server` bean, named `<name>`; an entry without one fails
construction. There is no selection key. The bundled `NewInstance` — the native
server named from `Config` on the configured address, nothing mounted — is not
registered as a bean; an application's `Server` bean calls it inside `Build`
and adds its routes, services or handler. Because `Server` is a bean type, it
injects whatever they need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then mount routes on
  `Instance.HTTP` (`Group`, `BindHandler`) or `Instance.WS`, register services
  on `Instance.GRPC`, or bind the handler with `Instance.TCP.SetHandler`. Native
  options join the call: `NewInstance(config, opts...)` for gRPC credentials
  and interceptors, `Instance.HTTP.EnableHTTPS` for TLS. This is the
  quick-start shape.
- **REPLACE.** Build the `Instance` your own way — your own `*ghttp.Server` or
  `*gtcp.Server` configured by hand, with `Addr` set — and return it from your
  `Server` bean. The lifecycle stays with the starter (`Run` starts after the
  ready signal, `Stop` shuts down). For `grpc` the lifecycle runs the grpcx
  server that `NewInstance` builds, so a `Server` bean always starts from
  `NewInstance` and passes its options to the call.

Per-server differences live in `Config`; a server with different routes or
services is a different `Server` bean. Never branch on `name` inside a `Server`
bean — `scripts/check-driver-name.sh` rejects it. The starter itself registers
no route, service, handler or middleware.

## Examples

Every example is its own module, self-asserts with a real client and prints
`SMOKE OK`. All but the two `naming-etcd` examples need no external service.

| Directory | What it shows |
| --- | --- |
| [`http/examples/basic`](http/examples/basic/) | one server, one `Server` bean injecting the `Greeter`, the native response-envelope middleware and a standard controller bound with `group.Bind` + `g.Meta` |
| [`http/examples/middleware`](http/examples/middleware/) | application middleware for request IDs and CORS, plus ghttp's native recovery turning a panic into a 500 without stopping the server |
| [`http/examples/naming-etcd`](http/examples/naming-etcd/) | the server registered in etcd by `name` (`gsvc.SetRegistry` before construction) and reached by a `g.Client().Discovery` request whose URL host is the service name; shutdown deregisters (needs docker: etcd) |
| [`http/examples/tls`](http/examples/tls/) | HTTPS enabled by native `EnableHTTPS` on `Instance.HTTP`; a plaintext request is refused and a wrong-CA client fails the handshake |
| [`http/examples/validation`](http/examples/validation/) | `v`-tag validation in a typed handler; invalid requests are rejected before the business code |
| [`http/examples/observability`](http/examples/observability/) | ghttp's native request metrics exported through `otelmetric`/Prometheus, and its native tracing exported to stdout |
| [`grpc/examples/basic`](grpc/examples/basic/) | two entries, each built by the `Server` bean that carries its own name, including a business error status |
| [`grpc/examples/tls`](grpc/examples/tls/) | TLS credentials as a native `grpc.ServerOption` handed to `NewInstance` by the `Server` bean; a plaintext call is rejected |
| [`grpc/examples/stream`](grpc/examples/stream/) | server-streaming and bidirectional-streaming RPCs registered on `Instance.GRPC` |
| [`grpc/examples/observability`](grpc/examples/observability/) | grpcx's native tracing interceptors exporting the server span to stdout, fully offline |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | two instances registered under one service name in etcd, both built by one `Server` type registered under both entry names; shutdown deregisters them (needs docker: etcd) |
| [`tcp/examples/basic`](tcp/examples/basic/) | a line-echo handler bound with `SetHandler` on `Instance.TCP`, including a business error reply |
| [`ws/examples/basic`](ws/examples/basic/) | a WebSocket echo handler bound on `Instance.WS` |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP and gRPC in one process: one `Server` bean per family, both injecting one shared `Greeter` bean, verified with real HTTP and gRPC clients |

## Lifecycle

An error from the `Server` fails at construction. `Run` starts every server
after the readiness signal. `http`, `ws` and `grpc` use goframe's non-blocking
start and drain through the native shutdown on `Stop`; `tcp` runs the blocking
accept loop in a goroutine and closes its listener on `Stop`.

## Limits worth knowing

- **`name` is a process-wide key for `http` and `ws`.** Both build
  `*ghttp.Server`, which goframe keeps in one named registry. Two entries
  sharing a name — even one `http` and one `ws` — are the same server.
- **The response envelope is the application's.** The starter wraps nothing.
  `ghttp.MiddlewareHandlerResponse` is a choice the `Server` bean makes.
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
