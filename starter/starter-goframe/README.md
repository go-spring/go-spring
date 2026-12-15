# starter-goframe

[English](README.md) | [中文](README_CN.md)

Runs GoFrame's four server families inside a Go-Spring application. Each
sub-package is its own starter with its own key family. Unlike go-zero, GoFrame
supports independent servers in one process, so every family accepts multiple
named entries:

| Sub-package | Key family | Native server | Configuration | Code seam |
| --- | --- | --- | --- | --- |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `addr`, `name`, `register-func` | `RegisterFunc` (native `*ghttp.Server`) |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `addr`, `name`, `register-func` | `RegisterFunc` (native `grpc.ServiceRegistrar`), plus native `grpc.ServerOption`s via `OptionsFunc` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `addr`, `name`, `register-func` | `RegisterFunc` (native `*gtcp.Server`) |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server` (WebSocket) | `addr`, `name`, `register-func` | `RegisterFunc` (native `*ghttp.Server`) |

The split is the point:

- **The starter binds the endpoint and identity only.** `addr` is required;
  `name` is the native server/service name. There are no parallel Go-Spring
  keys for timeouts, TLS, interceptor chains or any other native field.
- **Native code stays native.** TLS for `http`/`ws` is `EnableHTTPS`, set on the
  server the `RegisterFunc` receives. gRPC credentials and interceptors are
  `grpc.ServerOption`s returned by `OptionsFunc`. A raw TCP handler is bound
  with `SetHandler`.
- **One required code seam registers the application.** Every configured entry
  needs a `RegisterFunc` bean. Without one, startup fails instead of serving
  nothing.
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

func init() {
	gs.Provide(func(repo *Repo) StarterGoFrameHTTP.RegisterFunc {
		return func(name string, s *StarterGoFrameHTTP.Server) error {
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.GET("/greet", func(r *ghttp.Request) { r.Response.Write(repo.Greet()) })
			})
			return nil
		}
	})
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

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoFrameGRPC.RegisterFunc {
		return func(name string, s *StarterGoFrameGRPC.Server) error {
			greet.RegisterGreetServer(s.GRPC(), provider)
			return nil
		}
	})
}
```

```properties
spring.goframe-grpc.api.addr=127.0.0.1:8001
```

## Configuration

All four families bind the same three keys under their own prefix.

| Key | Default | Description |
| --- | --- | --- |
| `spring.goframe-<proto>.<name>.addr` | — (required) | Listen `host:port`. |
| `spring.goframe-<proto>.<name>.name` | `goframe` | Native server/service name. For `http` and `ws` it must be unique among the process's goframe HTTP servers. |
| `spring.goframe-<proto>.<name>.register-func` | — | Name of the `RegisterFunc` bean. Empty means the single such bean in the container — an error once several exist. |

`<proto>` is `http`, `grpc`, `tcp` or `ws`. The entry's server bean is named
`<family>.<name>`, for example `goframe-http.api`. The family prefix is
deliberate: a process may run `http.api` and `tcp.api`, and bare instance names
would collide.

## Examples

Every example is its own module, self-asserts with a real client and prints
`SMOKE OK`. All but `grpc/examples/naming-etcd` need no external service.

| Directory | What it shows |
| --- | --- |
| [`http/examples/basic`](http/examples/basic/) | one server, an injected `RegisterFunc`, the native response-envelope middleware and a typed handler |
| [`http/examples/middleware`](http/examples/middleware/) | application middleware for request IDs and CORS, plus ghttp's native recovery turning a panic into a 500 without stopping the server |
| [`http/examples/tls`](http/examples/tls/) | HTTPS enabled by native `EnableHTTPS` in the `RegisterFunc`; a plaintext request is refused and a wrong-CA client fails the handshake |
| [`http/examples/validation`](http/examples/validation/) | `v`-tag validation in a typed handler; invalid requests are rejected before the business code |
| [`http/examples/observability`](http/examples/observability/) | ghttp's native request metrics exported through `otelmetric`/Prometheus, and its native tracing exported to stdout |
| [`grpc/examples/basic`](grpc/examples/basic/) | two entries served by one `RegisterFunc` dispatcher, including a business error status |
| [`grpc/examples/tls`](grpc/examples/tls/) | TLS credentials as a native `grpc.ServerOption` from `OptionsFunc`; a plaintext call is rejected |
| [`grpc/examples/stream`](grpc/examples/stream/) | server-streaming and bidirectional-streaming RPCs registered on `Server.GRPC()` |
| [`grpc/examples/observability`](grpc/examples/observability/) | grpcx's native tracing interceptors exporting the server span to stdout, fully offline |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | two instances registered under one service name in etcd; shutdown deregisters them (needs docker: etcd) |
| [`tcp/examples/basic`](tcp/examples/basic/) | a line-echo handler bound with `SetHandler`, including a business error reply |
| [`ws/examples/basic`](ws/examples/basic/) | a WebSocket echo handler bound on `Server.WS()` |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP and gRPC in one process: one shared `Greeter` bean behind both protocols, verified with real HTTP and gRPC clients |

## Registration seam

`RegisterFunc` is called once per entry, with that entry's name and the live
server. Two shapes:

- **One dispatcher.** One bean; every entry omits `register-func` and the
  function switches on `name`.
- **One bean per entry.** N named beans; each entry names its own with
  `register-func`.

The shapes cannot be mixed through the empty key: once more than one
`RegisterFunc` bean exists, an entry that omits `register-func` is an ambiguity
error. The starter itself registers no route, service, handler or middleware.

## Lifecycle

A bad address, an `OptionsFunc` error or a `RegisterFunc` error fails at
construction. `Run` starts every server after the readiness signal. `http`,
`ws` and `grpc` use goframe's non-blocking start and drain through the native
shutdown on `Stop`; `tcp` runs the blocking accept loop in a goroutine and
closes its listener on `Stop`.

## Limits worth knowing

- **`name` is a process-wide key for `http` and `ws`.** Both build
  `*ghttp.Server`, which goframe keeps in one named registry. Two entries
  sharing a name — even one `http` and one `ws` — are the same server.
- **The response envelope is the application's.** The starter wraps nothing.
  `ghttp.MiddlewareHandlerResponse` is a choice the `RegisterFunc` makes.
- **No service registration is built in.** `grpcx`/`ghttp` snapshot `gsvc`'s
  registry when the server is constructed; call `gsvc.SetRegistry` before
  construction to register.
- **Raw TCP shutdown closes the listener only.** Established connections stay
  open until the handler returns and closes its `*gtcp.Conn`.
- **gRPC keeps dual shutdown paths.** grpcx installs its own gproc shutdown
  handler; Go-Spring still decides when shutdown begins, and `GracefulStop` is
  safe to call twice.
