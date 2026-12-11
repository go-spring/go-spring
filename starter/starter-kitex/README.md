# starter-kitex

[English](README.md) | [中文](README_CN.md)

`starter-kitex` turns each `${spring.kitex.<name>}` entry into one Kitex server bean exported as a
`gs.Server`. The starter registers no service and installs no interceptor or middleware: a
`Driver` owns the whole assembly. The bundled `DefaultDriver` is the standard assembly (a bare `server.Server` built from the entry's config (no middleware, registry or observability));
the application provides its own `Driver` bean when it wants to register services or add
native options.

```go
import StarterKitex "go-spring.org/starter-kitex"

type apiDriver struct {
	StarterKitex.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	return svr, echoservice.RegisterService(svr.Kitex(), &EchoServiceImpl{})
}

func init() {
	gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("kitexApiDriver")
}
```

```properties
spring.kitex.api.addr=:8888
spring.kitex.api.driver=kitexApiDriver
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.kitex.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.kitex.<name>.addr` | — (required) | Listen address; the instance does not exist without it |
| `spring.kitex.<name>.name` | `kitex` | Service name advertised in the server's basic info |
| `spring.kitex.<name>.compatible-unary-middleware` | `false` | Enable `server.WithCompatibleMiddlewareForUnary`, which thrift-generated services expect |

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then register services on `Server.Kitex()`.
- **Replace**: call `Config.ServerOptions`, append your own options (`server.WithSuite` / `WithRegistry` / `WithRegistryInfo` ...), build the server and return it through `StarterKitex.NewServer(cfg, server)`.

## Examples

| Directory | What it shows |
| --- | --- |
| [`example-basic`](example-basic/) | the basics: two instances with distinct addr/name, the REPLACE and ADD Driver shapes built from an injected bean, a server middleware and a client middleware, a business error code, and the port refusing connections after a graceful stop |
| [`example-retry`](example-retry/) | client-side failure retry from the kitex core package: a per-call `callopt.WithRetryPolicy`, three attempts for a failing read, and exactly one attempt when the policy is absent |
| [`example-tls`](example-tls/) | TLS owned by the Driver: `tls.NewListener` plus the gonet transport on the server, a TLS dialer plus the gonet transport on the client, generated certificates, and a plaintext client rejected in the handshake |
| [`example-stream`](example-stream/) | Thrift streaming generated with `kitex -streamx`: server, client and bidirectional streams over TTHeaderStreaming, stream middleware installed with `server.WithStreamOptions` / `client.WithStreamOptions`, and a self-test that ends every stream with `io.EOF` and leaves no handler running |
| [`example-naming-consul`](example-naming-consul/) | Consul service discovery: two instances register under one service name with `server.WithRegistry`, a `client.WithResolver` client reaches both through load balancing, and stopping one deregisters it so only the other answers (needs docker) |
| [`example-observability`](example-observability/) | Observability as Driver options: `monitor-prometheus` counts calls and serves `kitex_server_throughput` / `kitex_server_latency_us` on its own HTTP endpoint; the `obs-opentelemetry` server and client suites export spans over OTLP to Jaeger, where the self-test reads back `echo.EchoService/Echo` (needs docker) |

## Lifecycle

An unresolvable address fails at construction. `Run` serves after the readiness signal (Kitex binds its listener inside `Run`, so a port conflict surfaces there); `Stop` calls the native `Stop` and makes `Run` return.

## What lives in the application

Middleware, service registry (`server.WithRegistry`), tracing, metrics, access logs and governance are not built in. Pass the native `server.Option` in your Driver.

## Limits worth knowing

- **No built-in registry or observability.** The starter builds a bare native server. Registration (`server.WithRegistry` / `client.WithResolver`), tracing and metrics (`server.WithTracer` / `client.WithTracer`, or the `kitex-contrib` modules), access logs and governance are options the application's Driver passes.
- **Service registration belongs to the Driver.** The starter never registers a service, so the bundled `DefaultDriver` serves nothing. Register on `Server.Kitex()` (ADD) or build the server yourself with `Config.ServerOptions` and hand it to `NewServer` (REPLACE).
- **Thrift-generated code belongs to the application.** `kitex_gen/` and the `kitex`/`thriftgo` generators are the application's toolchain; the starter neither generates nor ships stubs.
- **Each entry is an independent server.** Unlike tRPC's one framework file per process, `${spring.kitex.<name>}` entries share nothing: each has its own Driver, addr, name and native options, and they run side by side.
- **`Stop` is one-shot and needs `Run` first.** Kitex's `Stop` only acts on a server whose `Run` has bound its listener, which is exactly the Go-Spring lifecycle order (servers run before they stop).
