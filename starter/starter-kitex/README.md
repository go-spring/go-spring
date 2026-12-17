# starter-kitex

[English](README.md) | [中文](README_CN.md)

Runs one Kitex server as a Go-Spring starter bean under `${spring.kitex}`.
Kitex's own model is one server per process, with several services registered on
it; the starter follows that and adds no instance level.

Kitex has no runtime config-file format — its native configuration is
`server.Option` values — so the starter has one code seam, the `Driver` bean,
and native options are work inside it:

```go
import StarterKitex "go-spring.org/starter-kitex"

type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	s, err := StarterKitex.NewServer(c, server.WithMiddleware(myMiddleware))
	if err != nil {
		return nil, err
	}
	return s, echoservice.RegisterService(s.Server(), &EchoServiceImpl{})
}

func init() {
	gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-service
spring.kitex.driver=api
```

## Configuration

The starter binds only the listener and the identity. Everything else is a
native option.

| Key | Default | Description |
| --- | --- | --- |
| `spring.kitex.addr` | — (required) | Listen address `host:port` |
| `spring.kitex.name` | `kitex` | Service name in the native basic info |
| `spring.kitex.compatible-unary-middleware` | `false` | Enable `server.WithCompatibleMiddlewareForUnary`, which thrift-generated services expect |
| `spring.kitex.driver` | — | Name of the `Driver` bean that assembles the server. Empty means the single `Driver` bean in the container — an ambiguity error once the application contributes its own, so name the bean to use |

## Building the server

`Driver` is the only code seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

The starter registers the bundled `DefaultDriver` — `NewServer` with
[Config.ServerOptions] only, no service registered — unconditionally, and the application
contributes its own `Driver` bean; the `driver` key selects it. Because the driver is a
bean, it injects whatever the services need.

Two customization shapes:

- **ADD to the default.** Call `DefaultDriver{}.CreateServer`, then register services on
  `Server.Server()`. Services can be registered until Run starts.
- **REPLACE the option list.** Options exist only when the server is built, so a driver
  that needs native `server.Option`s — TLS, registries, tracers, suites, middleware, message
  limits — calls `NewServer(c, opts...)` with them (they follow the configured ones), then
  registers its services on the result.

Per-process differences live in `Config`; never branch on `name` inside a driver —
`scripts/check-driver-name.sh` rejects it. A server left on `DefaultDriver` registers no
service: visible rather than silent.

## Examples

Every example is its own module and self-asserts with a real Kitex client.

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | one server, one generated Echo service, an injected `Greeter`, and a business error code read back by the client |
| [`examples/protobuf`](examples/protobuf/) | a protobuf-generated service serves both protobuf transports on one port — KitexProtobuf and gRPC — and the client picks per call with `client.WithTransportProtocol` |
| [`examples/generic`](examples/generic/) | a generic client with no stubs: it parses the Thrift IDL at runtime and calls the plain thrift server by method name with a JSON body |
| [`examples/middleware`](examples/middleware/) | native middleware on both sides of the call: server middleware and the TTHeader meta handler as native options in the Driver, client middleware from the client options |
| [`examples/retry`](examples/retry/) | client-side failure retry with a per-call `callopt.WithRetryPolicy`: three attempts for a failing call and exactly one when no policy is given |
| [`examples/stream`](examples/stream/) | server, client and bidirectional Thrift streams over TTHeaderStreaming, with stream middleware on both sides |
| [`examples/tls`](examples/tls/) | TLS as native options: a `tls.NewListener` plus the gonet transport on the server, a TLS dialer plus gonet on the client; a plaintext client is rejected |
| [`examples/naming-consul`](examples/naming-consul/) | Consul discovery: `server.WithRegistry` registers the instance, `client.WithResolver` reaches it by name, and stopping the native server deregisters it (needs docker) |
| [`examples/observability`](examples/observability/) | `monitor-prometheus` counts calls and serves them on its own endpoint; the `obs-opentelemetry` suites export spans to Jaeger, where the self-test reads them back (needs docker) |

## Lifecycle

An unresolvable `addr` or an error from the `Driver` fails at construction. `Run` serves after the readiness signal; Kitex binds its listener
inside `Run`, so a port conflict surfaces there. `Stop` calls the native `Stop`
and makes `Run` return.

## Limits worth knowing

- **No built-in registry or observability.** The starter builds a bare native
  server. Registration, tracing, metrics, access logs and governance are
  native `server.Option`s the application hands to `NewServer` in its `Driver`.
- **Service registration belongs to the application.** A server left on the
  bundled `DefaultDriver` registers no service.
- **Thrift-generated code belongs to the application.** `kitex_gen/` and the
  `kitex`/`thriftgo` generators are the application's toolchain.
- **One server per process.** Kitex's official model is a single server with
  several services; multi-instance load balancing needs several processes.
- **`Stop` is one-shot and needs `Run` first.** Kitex's `Stop` only acts on a
  server whose `Run` has bound its listener, which is the Go-Spring lifecycle
  order.
