# starter-kitex

[English](README.md) | [中文](README_CN.md)

`starter-kitex` runs one Kitex server as a Go-Spring starter bean under
`${spring.kitex}`, exported as a `gs.Server`. Kitex holds one server per
process, so there is no instance level: the several services of a process are
registered on that one server.

The starter registers no service and installs no interceptor or middleware.
Two beans own those:

- `RegisterFunc` (required) registers the application's services on the native
  server. It is the switch that creates the server bean: without one there is
  nothing to serve, so no `gs.Server` is registered at all.
- `OptionsFunc` (optional) returns native `server.Option` values appended after
  the configured ones. TLS, registries, tracers, suites and middleware live
  here. The starter supplies a no-op default through `gs.OnMissingBean`, so an
  application that needs none contributes nothing and one that needs any
  replaces the default.

```go
import StarterKitex "go-spring.org/starter-kitex"

func init() {
	gs.Provide(func() StarterKitex.RegisterFunc {
		return func(s server.Server) error {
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
spring.kitex.addr=:8888
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.kitex.addr` | — (required) | Listen address |
| `spring.kitex.name` | `kitex` | Service name advertised in the server's basic info |
| `spring.kitex.compatible-unary-middleware` | `false` | Enable `server.WithCompatibleMiddlewareForUnary`, which thrift-generated services expect |

## Extension points

`NewServer(c Config, opt OptionsFunc, r RegisterFunc)` applies the configured
options, appends the `OptionsFunc` options, builds the native server and calls
the `RegisterFunc` on it. An unresolvable address, an error from the
`OptionsFunc` or an error from the `RegisterFunc` is a construction error, so
startup fails instead of the first call.

- **RegisterFunc**: the native `server.Server` alone. What the services need is
  injected into the constructor that produces the function.
- **OptionsFunc**: receives the bound `Config` and returns native options.

## Examples

| Directory | What it shows |
| --- | --- |
| [`example-basic`](example-basic/) | the basics: one server, a `RegisterFunc` service and an injected `Greeter`, a server middleware and a client middleware through `OptionsFunc`, a business error code, and the port refusing connections after a graceful stop |
| [`example-retry`](example-retry/) | client-side failure retry from the kitex core package: a per-call `callopt.WithRetryPolicy`, three attempts for a failing read, and exactly one attempt when the policy is absent |
| [`example-tls`](example-tls/) | TLS owned by the `OptionsFunc`: `tls.NewListener` plus the gonet transport on the server, a TLS dialer plus the gonet transport on the client, generated certificates, and a plaintext client rejected in the handshake |
| [`example-stream`](example-stream/) | Thrift streaming generated with `kitex -streamx`: server, client and bidirectional streams over TTHeaderStreaming, stream middleware installed with `server.WithStreamOptions` / `client.WithStreamOptions`, and a self-test that ends every stream with `io.EOF` and leaves no handler running |
| [`example-naming-consul`](example-naming-consul/) | Consul service discovery with one server: `server.WithRegistry` in the `OptionsFunc` registers it, a `client.WithResolver` client reaches it by name, and stopping the native server deregisters it (needs docker) |
| [`example-observability`](example-observability/) | Observability as `OptionsFunc` options: `monitor-prometheus` counts calls and serves `kitex_server_throughput` / `kitex_server_latency_us` on its own HTTP endpoint; the `obs-opentelemetry` server and client suites export spans over OTLP to Jaeger, where the self-test reads back `echo.EchoService/Echo` (needs docker) |

## Lifecycle

An unresolvable address fails at construction. `Run` serves after the readiness
signal (Kitex binds its listener inside `Run`, so a port conflict surfaces
there); `Stop` calls the native `Stop` and makes `Run` return.

## What lives in the application

Middleware, service registry (`server.WithRegistry`), tracing, metrics, access
logs and governance are not built in. Return the native `server.Option` values
from an `OptionsFunc`.

## Limits worth knowing

- **No built-in registry or observability.** The starter builds a bare native
  server. Registration (`server.WithRegistry` / `client.WithResolver`), tracing
  and metrics (`server.WithTracer` / `client.WithTracer`, or the `kitex-contrib`
  modules), access logs and governance are options the application returns from
  its `OptionsFunc`.
- **Service registration belongs to the application.** The starter never
  registers a service, and without a `RegisterFunc` it creates no server bean.
- **Thrift-generated code belongs to the application.** `kitex_gen/` and the
  `kitex`/`thriftgo` generators are the application's toolchain; the starter
  neither generates nor ships stubs.
- **One server per process.** Kitex's official model is a single server with
  several services; multi-instance load balancing needs several processes, not
  several config entries.
- **`Stop` is one-shot and needs `Run` first.** Kitex's `Stop` only acts on a
  server whose `Run` has bound its listener, which is exactly the Go-Spring
  lifecycle order (servers run before they stop).
