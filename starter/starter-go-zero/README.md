# starter-go-zero

[English](README.md) | [中文](README_CN.md)

`starter-go-zero` turns go-zero's two server families into Go-Spring server
beans. Each sub-package is its own starter with its own key family and Config.
There is one server per process, so neither key has an instance name:

| Sub-package | Key | Native server | Extension points |
| --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest` | `rest.Server` (HTTP, WebSocket) | `RegisterFunc func(*rest.Server) error`, `OptionsFunc func(Config, *rest.RestConf) error` |
| `zrpc` | `spring.go-zero-zrpc` | `zrpc.RpcServer` (gRPC) | `RegisterFunc func(*grpc.Server) error`, `OptionsFunc func(Config, *zrpc.RpcServerConf) ([]grpc.ServerOption, error)` |

The starter mounts no route and registers no service. The application
contributes a `RegisterFunc` bean — without one there is no server bean at all
— and, when it needs native settings, an `OptionsFunc` bean that replaces the
starter's no-op default.

## Configuration

### rest (`spring.go-zero-rest`)

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero-rest.addr` | — (required) | Listen `host:port`; an empty host listens on all interfaces; the server does not exist without it |
| `spring.go-zero-rest.name` | `go-zero` | Service name |

### zrpc (`spring.go-zero-zrpc`)

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero-zrpc.addr` | — (required) | Listen `host:port`; the server does not exist without it |
| `spring.go-zero-zrpc.name` | `go-zero` | Service name |

## Usage

rest:

```go
import (
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.RegisterFunc {
		return func(s *rest.Server) error {
			s.AddRoutes(routes(ctrl))
			return nil
		}
	})

	// Optional: tune the native RestConf before construction (TLS, timeouts,
	// CORS, middlewares, the go-zero tracing/metrics agents).
	gs.Provide(func() StarterGoZeroREST.OptionsFunc {
		return func(c StarterGoZeroREST.Config, conf *rest.RestConf) error {
			conf.CertFile = "server.crt"
			conf.KeyFile = "server.key"
			return nil
		}
	})
}
```

zrpc:

```go
import (
	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.RegisterFunc {
		return func(s *grpc.Server) error {
			greet.RegisterGreetServer(s, provider)
			return nil
		}
	})

	gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
		return func(c StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
			conf.Etcd = discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet.rpc"}
			return []grpc.ServerOption{grpc.MaxRecvMsgSize(4 << 20)}, nil
		}
	})
}
```

## Examples

| Directory | What it shows |
| --- | --- |
| [`rest/example-basic`](rest/example-basic/) | one REST server mounted by a `RegisterFunc` that injects a handler bean; `httpx.OkJson` / `httpx.Error` with a process-wide error renderer; graceful `SIGTERM` stop |
| [`zrpc/example-basic`](zrpc/example-basic/) | one zrpc server; `OptionsFunc` sets `RpcServerConf` (`Health`, `Timeout`) and returns a unary interceptor plus a `grpc.ServerOption`; `RegisterFunc` registers the service; gRPC status business errors; graceful `SIGTERM` stop |
| [`rest/example-tls`](rest/example-tls/) | HTTPS from `RestConf.CertFile` / `KeyFile` set by the `OptionsFunc`, certificates generated into a temporary directory; asserts an HTTPS call and a rejected plaintext call |
| [`rest/example-validation`](rest/example-validation/) | request validation through `httpx.Parse` + a `Validate` method: a missing required field and a wrong type fail during parsing, an out-of-range value fails in `Validate`, and a handler counter proves none of them reached the business code; the app's own error renderer answers 400 |
| [`zrpc/example-tls`](zrpc/example-tls/) | TLS from the `grpc.Creds` option returned by `OptionsFunc` (the conf has no TLS field); a client uses `zrpc.WithTransportCredentials`; asserts a TLS call and a rejected plaintext call |
| [`zrpc/example-stream`](zrpc/example-stream/) | a hand-written `grpc.ServiceDesc` with server- and client-streaming methods registered by `RegisterFunc`; the client drives raw `grpc.ClientConn.NewStream` and asserts ordered replies plus the clean `io.EOF`; fully offline |
| [`zrpc/example-naming-etcd`](zrpc/example-naming-etcd/) | one zrpc server publishes under an etcd key via `RpcServerConf.Etcd` (set by `OptionsFunc`); a `RpcClientConf.Etcd` client resolves the key; `check.sh` also asserts the key is revoked after shutdown; needs etcd (`docker-compose.yml` + `check.sh`) |
| [`zrpc/example-observability`](zrpc/example-observability/) | the go-zero Prometheus agent (`ServiceConf.Prometheus` + the middleware) served on its own port, and tracing with `ServiceConf.Telemetry{Batcher: "file"}` writing spans to a JSON-lines file; `OptionsFunc` sets both, and the app scrapes its metrics and reads its spans back; fully offline |

Each example is its own module and self-asserts with a real client. All but the
naming example need no external service; that one starts etcd with its own
`check.sh`.

## Lifecycle

A bad address or an `OptionsFunc` error fails at construction. `Run` serves
after the readiness signal; go-zero binds its listener inside `Start` and panics
on a bind failure, which is its native behaviour. go-zero exposes no
per-server stop, so `Stop` runs go-zero's process-wide shutdown phase
(`proc.Shutdown`), the same listeners its own signal handler runs: every go-zero
server in the process closes its listener and drains, and `Run` returns.

zrpc runs its register callback when the server starts, because the
`*grpc.Server` only exists inside `Start`. A `RegisterFunc` error therefore
cannot fail `NewServer`; it is reported by `Run` as a start failure.

## Limits worth knowing

- **The starter binds two keys, not the native config.** `Config.RestConf` and
  `Config.RpcServerConf` fill only the address and name; every other field keeps
  its Go zero value, not the `json:"default=..."` default go-zero applies to a
  config file. So the native middlewares, timeouts and zrpc's `Health` are off,
  and the go-zero tracing/metrics agents are disabled, until the `OptionsFunc`
  sets them. This is deliberate: the starter adds no policy of its own.
- **One server per process per family.** go-zero's `proc.Shutdown` is shared by
  every go-zero server in the process, and its tracing/metrics agents are
  process-wide; running several instances in one process is not the model.
  Scale out with processes behind a registry.
- **zrpc registry is `RpcServerConf.Etcd` only.** There is no starter key for
  it: the `OptionsFunc` sets `conf.Etcd` (`discov.EtcdConf{Hosts, Key}`) before
  `zrpc.MustNewServer`, and zrpc publishes the server while it serves and
  revokes the lease on shutdown. `rest` has no registry at all; publish with
  `discov.NewPublisher` when needed.
- **Tracing and metrics are process-global go-zero agents.** An `OptionsFunc`
  that fills `ServiceConf.Telemetry` / `ServiceConf.Prometheus` turns them on
  for the whole process, and go-zero's `once` semantics mean the first server to
  construct wins.
- **Two log systems.** go-zero's `logx` and Go-Spring's logger are separate;
  both write to the console.

## What lives in the application

Tracing, metrics, logx writers, access logs, recovery, circuit breakers, rate
limiting, etcd registration and governance are not built in. Set them on the
native conf in your `OptionsFunc`, or register them in your `RegisterFunc`.
