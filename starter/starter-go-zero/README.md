# starter-go-zero

[English](README.md) | [中文](README_CN.md)

`starter-go-zero` turns each `${spring.go-zero.<family>.<name>}` entry into one go-zero server bean
exported as a `gs.Server`. Every sub-package is its own starter with its own key family, Config and
`Driver`; the starter mounts no route and registers no service — a `Driver` owns the whole assembly.
The bundled `DefaultDriver` is the standard assembly: a bare native server built from the entry's
config.

| Sub-package | Key family | Native server | ADD shape | REPLACE shape |
| --- | --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest.<name>` | `rest.Server` (HTTP, WebSocket) | embed `DefaultDriver`, mount routes on `Server.REST()` | `Config.RestConf` + `rest.MustNewServer` |
| `zrpc` | `spring.go-zero-zrpc.<name>` | `zrpc.RpcServer` (gRPC) | interceptors/options on `Server.ZRPC()` only — zrpc exposes no registration handle | `Config.RpcServerConf` + `zrpc.MustNewServer(conf, register)` |

The `driver` key of an instance names the `Driver` bean that assembles it
(`spring.<family>.<name>.driver`). One process may run several entries of either family, each on its
own address.

```go
import (
	"context"

	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

type apiDriver struct {
	StarterGoZeroREST.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.REST().AddRoutes(routes)
	return svr, nil
}

func init() {
	gs.Provide(func() StarterGoZeroREST.Driver { return apiDriver{} }).Name("apiDriver")
}
```

## Configuration

### rest (`${spring.go-zero-rest.<name>}`)

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero-rest.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.go-zero-rest.<name>.addr` | — (required) | Listen `host:port`; an empty host listens on all interfaces; the instance does not exist without it |
| `spring.go-zero-rest.<name>.name` | `go-zero` | Service name |

### zrpc (`${spring.go-zero-zrpc.<name>}`)

| Key | Default | Description |
| --- | --- | --- |
| `spring.go-zero-zrpc.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.go-zero-zrpc.<name>.addr` | — (required) | Listen `host:port`; the instance does not exist without it |
| `spring.go-zero-zrpc.<name>.name` | `go-zero` | Service name |

## Examples

| Directory | What it shows |
| --- | --- |
| [`rest/example-basic`](rest/example-basic/) | two REST instances from one injected Driver bean; `httpx.OkJson` / `httpx.Error` with a process-wide error renderer; the `driver` key selecting the bean; graceful `SIGTERM` stop |
| [`zrpc/example-basic`](zrpc/example-basic/) | two zrpc instances from one REPLACE Driver; native `RpcServerConf` (`Health`, `Timeout`), a unary interceptor and a `grpc.ServerOption`; gRPC status business errors; graceful `SIGTERM` stop |
| [`rest/example-tls`](rest/example-tls/) | HTTPS from the native `RestConf.CertFile` / `KeyFile`, generated into a temporary directory; a REPLACE Driver sets the fields; asserts an HTTPS call and a rejected plaintext call |
| [`rest/example-validation`](rest/example-validation/) | request validation through `httpx.Parse` + a `Validate` method: a missing required field and a wrong type fail during parsing, an out-of-range value fails in `Validate`, and a handler counter proves none of them reached the business code; the app's own error renderer answers 400 |
| [`zrpc/example-tls`](zrpc/example-tls/) | TLS from `grpc.Creds` via `RpcServer.AddOptions` (the conf has no TLS field); a client uses `zrpc.WithTransportCredentials`; asserts a TLS call and a rejected plaintext call |
| [`zrpc/example-stream`](zrpc/example-stream/) | a hand-written `grpc.ServiceDesc` with server- and client-streaming methods registered through a REPLACE Driver; the client drives raw `grpc.ClientConn.NewStream` and asserts ordered replies plus the clean `io.EOF`; fully offline |
| [`zrpc/example-naming-etcd`](zrpc/example-naming-etcd/) | two zrpc instances publish under one etcd key via `RpcServerConf.Etcd` (a REPLACE Driver sets it); a `RpcClientConf.Etcd` client resolves both by key and the app asserts both through `x-instance`; needs etcd (`docker-compose.yml` + `check.sh`) |
| [`zrpc/example-observability`](zrpc/example-observability/) | the go-zero Prometheus agent (`ServiceConf.Prometheus` + the middleware) served on its own port, and tracing with `ServiceConf.Telemetry{Batcher: "file"}` writing spans to a JSON-lines file; a REPLACE Driver sets both, and the app scrapes its metrics and reads its spans back; fully offline |

Each example is its own module and self-asserts with a real client. All but the naming example need
no external service; that one starts etcd with its own `check.sh`.

## Lifecycle

A bad address fails at construction. `Run` serves after the readiness signal; go-zero binds its
listener inside `Start` and panics on a bind failure, which is its native behaviour. go-zero exposes
no per-server stop, so `Stop` runs go-zero's process-wide shutdown phase (`proc.Shutdown`), the same
listeners its own signal handler runs: every go-zero server in the process closes its listener and
drains, and `Run` returns.

## Limits worth knowing

- **The starter binds three keys, not the native config.** `Config.RestConf` and
  `Config.RpcServerConf` fill only the address and name; every other field keeps its Go zero value,
  not the `json:"default=..."` default go-zero applies to a config file. So the native middlewares,
  timeouts and zrpc's `Health` are off, and the go-zero tracing/metrics agents are disabled, until a
  Driver sets them. This is deliberate: the starter adds no policy of its own.
- **One process-wide shutdown phase.** go-zero's `proc.Shutdown` is shared by every go-zero server
  in the process, so stopping any one of them closes all of them at once. Instance config is
  per-entry; lifecycle is per-process.
- **zrpc registry is `RpcServerConf.Etcd` only.** There is no starter key for it: a Driver that
  REPLACE-builds the server sets `conf.Etcd` (`discov.EtcdConf{Hosts, Key}`) before
  `zrpc.MustNewServer`, and zrpc publishes the instance while it serves. `rest` has no registry at
  all; publish with `discov.NewPublisher` in the Driver if needed.
- **Tracing and metrics are process-global go-zero agents.** A Driver that fills
  `ServiceConf.Telemetry` / `ServiceConf.Prometheus` turns them on for the whole process, and
  go-zero's `once` semantics mean the first server to construct wins.
- **Two log systems.** go-zero's `logx` and Go-Spring's logger are separate; both write to the
  console.

## What lives in the application

Tracing, metrics, logx writers, access logs, recovery, circuit breakers, rate limiting, etcd
registration and governance are not built in. Set them on the native conf in your Driver, or mount
them in your Driver.
