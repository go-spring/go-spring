# starter-kitex

[English](README.md) | [中文](README_CN.md)

Runs one Kitex server as a Go-Spring starter bean under `${spring.kitex}`.
Kitex's own model is one server per process, with several services registered on
it; the starter follows that and adds no instance level.

Kitex has no runtime config-file format — its native configuration is
`server.Option` values — so the starter has one code seam and one native option
hook:

- `RegisterFunc` (required) registers the application's services on the native
  server and is handed the configured service name. A configured server without
  one fails at startup instead of silently serving nothing.
- `OptionsFunc` (optional) returns native `server.Option` values: TLS,
  registries, tracers, suites, middleware and message limits. The starter
  supplies a no-op default through `gs.OnMissingBean`, so an application that
  needs none contributes nothing.

```go
import StarterKitex "go-spring.org/starter-kitex"

func init() {
	gs.Provide(func() StarterKitex.RegisterFunc {
		return func(name string, s server.Server) error {
			return echoservice.RegisterService(s, &EchoServiceImpl{})
		}
	}).Caller(1)

	gs.Provide(func() StarterKitex.OptionsFunc {
		return func(StarterKitex.Config) ([]server.Option, error) {
			return []server.Option{server.WithMiddleware(myMiddleware)}, nil
		}
	}).Caller(1)
}
```

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-service
```

## Configuration

The starter binds only the listener and the identity. Everything else is a
native option.

| Key | Default | Description |
| --- | --- | --- |
| `spring.kitex.addr` | — (required) | Listen address `host:port` |
| `spring.kitex.name` | `kitex` | Service name in the native basic info; passed to `RegisterFunc` |
| `spring.kitex.compatible-unary-middleware` | `false` | Enable `server.WithCompatibleMiddlewareForUnary`, which thrift-generated services expect |
| `spring.kitex.register-func` | — | Name of the `RegisterFunc` bean; empty means the single one in the container |

## Examples

Every example is its own module and self-asserts with a real Kitex client.

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | one server, one generated Echo service, an injected `Greeter`, and a business error code read back by the client |
| [`examples/middleware`](examples/middleware/) | native middleware on both sides of the call: server middleware and the TTHeader meta handler from `OptionsFunc`, client middleware from the client options |
| [`examples/retry`](examples/retry/) | client-side failure retry with a per-call `callopt.WithRetryPolicy`: three attempts for a failing call and exactly one when no policy is given |
| [`examples/stream`](examples/stream/) | server, client and bidirectional Thrift streams over TTHeaderStreaming, with stream middleware on both sides |
| [`examples/tls`](examples/tls/) | TLS as native options: a `tls.NewListener` plus the gonet transport on the server, a TLS dialer plus gonet on the client; a plaintext client is rejected |
| [`examples/naming-consul`](examples/naming-consul/) | Consul discovery: `server.WithRegistry` registers the instance, `client.WithResolver` reaches it by name, and stopping the native server deregisters it (needs docker) |
| [`examples/observability`](examples/observability/) | `monitor-prometheus` counts calls and serves them on its own endpoint; the `obs-opentelemetry` suites export spans to Jaeger, where the self-test reads them back (needs docker) |

## Lifecycle

An unresolvable `addr`, an `OptionsFunc` error or a `RegisterFunc` error fails at
construction. `Run` serves after the readiness signal; Kitex binds its listener
inside `Run`, so a port conflict surfaces there. `Stop` calls the native `Stop`
and makes `Run` return.

## Limits worth knowing

- **No built-in registry or observability.** The starter builds a bare native
  server. Registration, tracing, metrics, access logs and governance are
  native `server.Option`s the application returns from `OptionsFunc`.
- **Service registration belongs to the application.** Without a
  `RegisterFunc`, the starter creates no server bean, and a configured server
  without one fails validation.
- **Thrift-generated code belongs to the application.** `kitex_gen/` and the
  `kitex`/`thriftgo` generators are the application's toolchain.
- **One server per process.** Kitex's official model is a single server with
  several services; multi-instance load balancing needs several processes.
- **`Stop` is one-shot and needs `Run` first.** Kitex's `Stop` only acts on a
  server whose `Run` has bound its listener, which is the Go-Spring lifecycle
  order.
