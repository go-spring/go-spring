# starter-go-zero

[English](README.md) | [中文](README_CN.md)

Runs go-zero's two server families inside a Go-Spring application. Each
sub-package is its own starter with its own key family. There is one server per
process, so neither key has an instance name:

| Sub-package | Key | Native server | Configuration | Code seam |
| --- | --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest` | `rest.Server` (HTTP, WebSocket) | native `rest.RestConf` file | `Driver` bean: native `rest.RunOption`s and the routes |
| `zrpc` | `spring.go-zero-zrpc` | `zrpc.RpcServer` (gRPC) | native `zrpc.RpcServerConf` file | `Driver` bean: native `grpc.ServerOption`s and the services |

The split is the point:

- **Native configuration stays native.** `rest.RestConf` and
  `zrpc.RpcServerConf` are loaded by go-zero's own `conf.Load` from a
  `config-file`. TLS, timeouts, max bodies/connections, health, etcd
  registration, the built-in middleware switches and the tracing/metrics agents
  are configured with go-zero's keys, not with parallel Go-Spring keys.
- **The starter binds the endpoint only.** `addr` is required and always wins
  over the file's `Host`/`Port` (rest) or `ListenOn` (zrpc); `name` optionally
  overrides the file's service name.
- **One code seam assembles the application.** The application's `Driver` bean
  mounts routes (rest) or services (zrpc) and carries the native code options —
  only what go-zero expresses as code rather than configuration:
  `rest.RunOption` (custom 404, CORS, file routes) and `grpc.ServerOption` (TLS
  credentials, interceptors, message limits). Each starter registers a
  `DefaultDriver` (the standard assembly, nothing mounted) and the family-level
  `driver` key names the application's.

## Quick start

When both servers run in one process, the process-wide `service.ServiceConf`
they share (`Mode`, `Log`, `Telemetry`, `DevServer`, `Shutdown`, `Profiling`) is
loaded once from `spring.go-zero.config-file` and overlaid onto both servers;
each protocol file keeps only its own fields and its own `Name`. See
[`examples/rest-zrpc`](examples/rest-zrpc/).

rest:

```go
import (
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

type apiDriver struct{ ctrl *Controller }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	s, err := StarterGoZeroREST.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	routes(s.REST(), d.ctrl)
	return s, nil
}

func init() {
	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.Driver { return &apiDriver{ctrl} }).Name("api")
}
```

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=etc/api.yaml
spring.go-zero-rest.driver=api
```

zrpc:

```go
import (
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

type apiDriver struct{ provider *GreetProvider }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	// zrpc builds the *grpc.Server when the server starts, so the registration
	// is a ServiceRegistrar handed to NewServer.
	return StarterGoZeroZRPC.NewServer(c, nil, func(_ string, s *grpc.Server) error {
		return greet.RegisterGreetServer(s, d.provider)
	})
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.Driver { return &apiDriver{provider} }).Name("api")
}
```

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=etc/greet.yaml
spring.go-zero-zrpc.driver=api
```

`conf.Load` applies go-zero's `json:"default=..."` values, so a native file
behaves exactly as it does in a plain go-zero service. The file must therefore
be a complete native config: rest needs `Name`, `Host` and `Port`, zrpc needs
`Name` and `ListenOn`. The starter's `addr` then replaces the endpoint.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero.config-file` | — | Native go-zero `ServiceConf` file shared by every go-zero server in the process; loaded with `conf.Load` |
| `spring.go-zero-rest.addr` | — (required) | Listen `host:port`; an empty host means `0.0.0.0` |
| `spring.go-zero-rest.name` | file's, then `go-zero` | Native service name |
| `spring.go-zero-rest.config-file` | — | Native go-zero config (`.yaml`, `.yml`, `.json`, `.json5`, `.toml`) loaded with `conf.Load` |
| `spring.go-zero-rest.driver` | — | Name of the `Driver` bean that assembles the server. Empty means the single `Driver` bean in the container — an ambiguity error once the application contributes its own, so name the bean to use |
| `spring.go-zero-zrpc.addr` | — (required) | gRPC listen address |
| `spring.go-zero-zrpc.name` | file's, then `go-zero` | Native service name |
| `spring.go-zero-zrpc.config-file` | — | Native go-zero config loaded with `conf.Load` |
| `spring.go-zero-zrpc.driver` | — | Name of the `Driver` bean that assembles the server. Empty means the single `Driver` bean in the container — an ambiguity error once the application contributes its own, so name the bean to use |

## Building the server

Each sub-package exports the same seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

The starter registers the bundled `DefaultDriver` — `NewServer` on the native
config, nothing mounted — unconditionally; the application contributes its own
`Driver` bean and the `driver` key selects it. Because the driver is a bean, it
injects whatever the routes or services need. Native options are work inside
it: the driver calls `NewServer(c, shared, opts...)` (rest) or
`NewServer(c, shared, register, opts...)` (zrpc) itself with the
`rest.RunOption`s / `grpc.ServerOption`s it wants; the shared
`*service.ServiceConf` is the optional bean it injects (`TagArg("?")`). A
server left on `DefaultDriver` mounts no route and registers no service. Never
branch on `name` inside a driver — `scripts/check-driver-name.sh` rejects it.

## Examples

Every example is its own module and self-asserts with a real client. All but the
naming example need no external service.

| Directory | What it shows |
| --- | --- |
| [`rest/examples/basic`](rest/examples/basic/) | one REST server: native `conf/api.yaml` (name, timeout, middleware switches), a `Driver` with an injected bean, a business-error renderer, and the native timeout middleware cutting `/slow` |
| [`rest/examples/config`](rest/examples/config/) | the division between the two native paths: `MaxBytes` and middleware switches from the config file, a custom 404 as a `rest.RunOption` from the `Driver` |
| [`rest/examples/middleware`](rest/examples/middleware/) | built-in middleware from the config file, application middleware through `s.Use`, and go-zero's native recovery turning a panic into a 500 without taking the server down |
| [`rest/examples/tls`](rest/examples/tls/) | HTTPS with `CertFile`/`KeyFile` in the native file, certificates generated into `certs/` before wiring; a plaintext client is rejected |
| [`rest/examples/validation`](rest/examples/validation/) | `httpx.Parse` + `Validate`: missing fields and wrong types fail during parsing, an out-of-range value fails in `Validate`, and a handler counter proves none reached the business code |
| [`rest/examples/observability`](rest/examples/observability/) | the native Prometheus agent and tracing with `Telemetry{Batcher: "file"}` configured in the file; the app scrapes its metrics and reads its span back, fully offline |
| [`rest/examples/stream`](rest/examples/stream/) | server-sent events through `http.Flusher`; go-zero's native timeout handler bypasses `Accept: text/event-stream`, and the self-test proves the events were flushed one by one |
| [`rest/examples/websocket`](rest/examples/websocket/) | a WebSocket route on the native `rest.Server`: a hand-written upgrade loop that owns the connection and answers one frame per frame; a malformed frame is answered without dropping the connection |
| [`zrpc/examples/basic`](zrpc/examples/basic/) | one zrpc server: native `conf/greet.yaml` (timeout, health), and a `Driver` carrying a unary interceptor and a message-size limit as native `grpc.ServerOption`s |
| [`zrpc/examples/tls`](zrpc/examples/tls/) | TLS credentials as a native `grpc.ServerOption` handed over by the `Driver`; the config file owns the rest of the server |
| [`zrpc/examples/stream`](zrpc/examples/stream/) | a hand-written `grpc.ServiceDesc` with server- and client-streaming methods; the client drives raw `grpc.ClientConn.NewStream` |
| [`zrpc/examples/naming-etcd`](zrpc/examples/naming-etcd/) | etcd registration is a native `RpcServerConf.Etcd` field in the config file; `check.sh` also asserts the key is revoked after shutdown (needs etcd) |
| [`zrpc/examples/observability`](zrpc/examples/observability/) | the native Prometheus and tracing agents from the config file, read back from the metrics endpoint and the span file, fully offline |
| [`examples/rest-zrpc`](examples/rest-zrpc/) | rest and zrpc in one process: one shared `Greeter` bean behind both protocols, a shared `conf/service.yaml` for the process-wide `ServiceConf`, and a `SIGTERM` that closes both ports |

## Lifecycle

A bad config file, a bad address or an error from the `Driver` fails at
construction — except zrpc, whose register callback only runs
inside `Start` because the `*grpc.Server` does not exist before then; the
starter reports that error from `Run`. `Run` serves after the readiness signal.
go-zero binds its listener inside `Start` and panics on a bind failure, which is
its native behaviour. go-zero exposes no per-server stop, so `Stop` runs its
process-wide shutdown phase (`proc.Shutdown`), the same listeners its own signal
handler runs.

## Limits worth knowing

- **One server per process per family.** go-zero's `proc.Shutdown`, `logx` and
  its agents are process-wide. Scale out with processes, not with config
  entries.
- **A port conflict is found late, and as a panic.** The address is not probed
  at construction; go-zero reports an address it cannot listen on by panicking
  out of `Start`, which Go-Spring's runtime turns into a failed startup.
- **The native file must be complete.** Because `conf.Load` applies go-zero's
  required-field checks, `Host`/`Port` (rest) and `ListenOn` (zrpc) must be in
  the file even though `addr` replaces them.
- **Two log systems.** go-zero's `logx` and Go-Spring's logger are separate;
  both write to the console.
- **There is no instance level.** A process that needs both a REST and a gRPC
  server configures `spring.go-zero-rest` and `spring.go-zero-zrpc`; they are
  two starters sharing go-zero's process-wide shutdown. Each native server
  calls `ServiceConf.SetUp` on its own, so configure the process-wide fields
  in one shared `spring.go-zero.config-file` instead of duplicating them in
  both protocol files.
