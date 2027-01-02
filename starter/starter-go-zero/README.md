# starter-go-zero

[English](README.md) | [中文](README_CN.md)

Runs go-zero's two server families inside a Go-Spring application. Each
sub-package is its own starter with its own key family, and each family holds one
server per process, so neither key has an instance name. The starter decides that
the server exists, where it listens and which native config file it loads; the
application's `Server` bean builds the server and mounts its routes or registers
its services. Design notes live in the package docs (`go doc
go-spring.org/starter-go-zero/rest`, `go doc go-spring.org/starter-go-zero/zrpc`).

| Sub-package | Key | Native server | Configuration | What the `Server` bean mounts |
| --- | --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest` | `rest.Server` (HTTP, WebSocket) | native `rest.RestConf` file | routes, middleware, `rest.RunOption`s |
| `zrpc` | `spring.go-zero-zrpc` | `zrpc.RpcServer` (gRPC) | native `zrpc.RpcServerConf` file | services, `grpc.ServerOption`s |

The split works like this:

- **Native configuration stays native.** `rest.RestConf` and
  `zrpc.RpcServerConf` are loaded by go-zero's own `conf.Load` from a
  `config-file`. Timeouts, max bodies/connections, health, etcd registration,
  the built-in middleware switches and the tracing/metrics agents are
  configured with go-zero's keys, not with parallel Go-Spring keys. TLS differs
  by half: `rest.RestConf` carries it (`CertFile`/`KeyFile`), so rest keeps
  go-zero's keys; `zrpc.RpcServerConf` has no TLS field — go-zero takes it as a
  `grpc.ServerOption` in code — so zrpc binds the shared `tls.*` block and
  `NewInstance` turns it into that option.
- **The starter binds the endpoint only.** `addr` is required and always wins
  over the file's `Host`/`Port` (rest) or `ListenOn` (zrpc); `name` optionally
  overrides the file's service name.
- **One `Server` bean assembles the application.** It mounts routes (rest) or
  registers services (zrpc) and carries the native code options, which are the
  only things go-zero expresses as code rather than configuration:
  `rest.RunOption` (custom 404, CORS, file routes) and `grpc.ServerOption`
  (interceptors, message limits).

## Quick start

When both servers run in one process, the process-wide `service.ServiceConf`
they share (`Mode`, `Log`, `Telemetry`, `DevServer`, `Shutdown`, `Profiling`) is
loaded once from `spring.go-zero.config-file`. A `Server` bean that wants it
injects it as an optional bean and hands it to `NewInstance`; each protocol
file keeps only its own fields and its own `Name`. See
[`examples/rest-zrpc`](examples/rest-zrpc/).

rest:

```go
import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

type apiServer struct{ ctrl *Controller }

func (s *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(instance.REST, s.ctrl)
	return instance, nil
}

func init() {
	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.Server { return &apiServer{ctrl} }).Name("go-zero-rest")
}
```

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=etc/api.yaml
```

zrpc:

```go
import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

type apiServer struct{ provider *GreetProvider }

func (s *apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	// zrpc builds the *grpc.Server when the server starts, so the registration
	// is a ServiceRegistrar handed to NewInstance.
	return StarterGoZeroZRPC.NewInstance(config, nil, func(_ string, grpcSvr *grpc.Server) error {
		return greet.RegisterGreetServer(grpcSvr, s.provider)
	})
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.Server { return &apiServer{provider} }).Name("go-zero-zrpc")
}
```

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=etc/greet.yaml
```

`conf.Load` applies go-zero's `json:"default=..."` values, so a native file
behaves exactly as it does in a plain go-zero service. The file must therefore
be a complete native config: rest needs `Name`, `Host` and `Port`, zrpc needs
`Name` and `ListenOn`. The starter's `addr` then replaces the endpoint. Without
a file, go-zero's defaults apply.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero.config-file` | — | Native go-zero `ServiceConf` file shared by every go-zero server in the process; loaded with `conf.Load`, provided as the `*service.ServiceConf` bean |
| `spring.go-zero-rest.addr` | — (required) | Listen `host:port`; an empty host means `0.0.0.0` |
| `spring.go-zero-rest.name` | file's, then `go-zero` | Native service name |
| `spring.go-zero-rest.config-file` | — | Native go-zero config (`.yaml`, `.yml`, `.json`, `.json5`, `.toml`) loaded with `conf.Load` |
| `spring.go-zero-zrpc.addr` | — (required) | gRPC listen address |
| `spring.go-zero-zrpc.name` | file's, then `go-zero` | Native service name |
| `spring.go-zero-zrpc.config-file` | — | Native go-zero config loaded with `conf.Load` |
| `spring.go-zero-zrpc.tls.enabled` | `false` | Serve gRPC over TLS: `NewInstance` adds a `grpc.Creds` option built from the block, before the native options; off leaves the server plaintext |
| `spring.go-zero-zrpc.tls.cert-file` / `spring.go-zero-zrpc.tls.key-file` | — (required with `tls.enabled`) | the server pair, PEM |
| `spring.go-zero-zrpc.tls.ca-file` | (empty) | bundle of CAs trusted to sign client certificates; setting it requires and verifies client certificates (mutual TLS) |
| `spring.go-zero-zrpc.tls.server-name`, `spring.go-zero-zrpc.tls.insecure-skip-verify` | (empty) / `false` | client-side knobs of the shared block; no effect on the server |

In each family the `Server` bean is named `go-zero-rest` or `go-zero-zrpc`, and
the `gs.Server` bean the starter registers carries the same name.

## Building the server

Each sub-package exports the same seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once with the family's name and `Config`, and returns the server
ready to serve; the starter wraps it as the family's `ServerStarter`, which owns
the lifecycle. Each family requires exactly one `Server` bean, named after the
family, and a process with no `Server` bean fails construction. There is no
selection key. The bundled `NewInstance` is not registered as a bean; an
application's `Server` bean calls it inside `Build` and mounts what it owns on
what comes back: `Instance.REST` for routes and middleware, a `ServiceRegistrar`
for zrpc services. Because `Server` is a bean type, it injects whatever the
routes or services need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then mount routes, middleware and
  services on `Instance.REST` or through the registrar. This is the quick-start
  shape.
- **REPLACE.** Build the `Instance` your own way: `NewInstance` takes the native
  options — `NewInstance(c, shared, opts...)` (rest) or `NewInstance(c, shared,
  register, opts...)` (zrpc) — so a `Server` bean hands it the `rest.RunOption`s
  or `grpc.ServerOption`s it wants. The lifecycle stays with the starter (`Run`
  starts after the ready signal, `Stop` runs go-zero's shutdown phase).

Both constructors take the shared `*service.ServiceConf` as their second
argument and apply it on top of the file's. A `Server` bean that wants it injects
it as an optional bean, which is nil when the process sets no
`spring.go-zero.config-file`:

```go
gs.Provide(func(shared *service.ServiceConf) StarterGoZeroREST.Server { return &apiServer{shared} }, gs.TagArg("?")).Name("go-zero-rest")
```

Never branch on `name` inside a `Server` bean — `scripts/check-driver-name.sh`
rejects it. Per-process differences belong in `Config` and in the config file it
names.

## Examples

Every example is its own module and self-asserts with a real client. All but the
naming example need no external service.

| Directory | What it shows |
| --- | --- |
| [`rest/examples/basic`](rest/examples/basic/) | one REST server: native `conf/api.yaml` (name, timeout, middleware switches), a `Server` bean with an injected bean, a business-error renderer, and the native timeout middleware cutting `/slow` |
| [`rest/examples/config`](rest/examples/config/) | the division between the two native paths: `MaxBytes` and middleware switches from the config file, a custom 404 as a `rest.RunOption` the `Server` bean hands to `NewInstance` |
| [`rest/examples/middleware`](rest/examples/middleware/) | built-in middleware from the config file, application middleware through `s.Use`, and go-zero's native recovery turning a panic into a 500 without taking the server down |
| [`rest/examples/tls`](rest/examples/tls/) | HTTPS with `CertFile`/`KeyFile` in the native file, certificates generated into `certs/` before wiring; a plaintext client is rejected |
| [`rest/examples/validation`](rest/examples/validation/) | `httpx.Parse` + `Validate`: missing fields and wrong types fail during parsing, an out-of-range value fails in `Validate`, and a handler counter proves none reached the business code |
| [`rest/examples/observability`](rest/examples/observability/) | the native Prometheus agent and tracing with `Telemetry{Batcher: "file"}` configured in the file; the app scrapes its metrics and reads its span back, fully offline |
| [`rest/examples/stream`](rest/examples/stream/) | server-sent events through `http.Flusher`; go-zero's native timeout handler bypasses `Accept: text/event-stream`, and the self-test proves the events were flushed one by one |
| [`rest/examples/websocket`](rest/examples/websocket/) | a WebSocket route on the native `rest.Server`: a hand-written upgrade loop that owns the connection and answers one frame per frame; a malformed frame is answered without dropping the connection |
| [`zrpc/examples/basic`](zrpc/examples/basic/) | one zrpc server: native `conf/greet.yaml` (timeout, health), and a `Server` bean carrying a unary interceptor and a message-size limit as native `grpc.ServerOption`s |
| [`zrpc/examples/tls`](zrpc/examples/tls/) | TLS credentials as a native `grpc.ServerOption` the `Server` bean hands to `NewInstance`; the config file owns the rest of the server |
| [`zrpc/examples/stream`](zrpc/examples/stream/) | a hand-written `grpc.ServiceDesc` with server- and client-streaming methods; the client drives raw `grpc.ClientConn.NewStream` |
| [`zrpc/examples/naming-etcd`](zrpc/examples/naming-etcd/) | etcd registration is a native `RpcServerConf.Etcd` field in the config file; `check.sh` also asserts the key is revoked after shutdown (needs etcd) |
| [`zrpc/examples/observability`](zrpc/examples/observability/) | the native Prometheus and tracing agents from the config file, read back from the metrics endpoint and the span file, fully offline |
| [`examples/rest-zrpc`](examples/rest-zrpc/) | rest and zrpc in one process: one shared `Greeter` bean behind both protocols, two `Server` beans named after their families, a shared `conf/service.yaml` for the process-wide `ServiceConf`, and a `SIGTERM` that closes both ports |

## Lifecycle

A bad address fails at config bind time, a bad config file or an error from the
`Server` bean fails at construction, with one exception: zrpc's register
callback only runs inside `Start`, because the `*grpc.Server` does not exist
before then, so the starter reports that error from `Run`. `Run` serves after
the readiness signal. go-zero binds its listener inside `Start` and panics on a
bind failure; the starter recovers that panic in the `Run` goroutine and
returns it as a `Run` error. go-zero exposes no per-server stop, so `Stop` runs
its process-wide shutdown phase (`proc.Shutdown`), the same listeners its own
signal handler runs.

## Limits worth knowing

- **One server per process per family.** go-zero's `proc.Shutdown`, `logx` and
  its agents are process-wide. Scale out with processes, not with config
  entries.
- **A port conflict is found late, after the readiness signal.** The address is
  not probed at construction; go-zero reports an address it cannot listen on by
  panicking out of `Start`, which the starter recovers into a `Run` error on the
  normal shutdown path.
- **go-zero installs its own signal handler.** Importing the starter makes
  `core/proc`'s package init install handlers for SIGTERM/SIGINT/SIGUSR1/SIGUSR2:
  SIGTERM first wraps up for about 1s, then closes the listeners, then re-sends
  the same signal about 5.5s later (whose default action kills the process), so
  a graceful shutdown that takes longer is cut off; raise
  `Shutdown.WrapUpTime` / `WaitTime` in the shared `service.yaml` to widen the
  window.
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
