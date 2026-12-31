# starter-kitex

[English](README.md) | [中文](README_CN.md)

Runs one Kitex server inside a Go-Spring application. Kitex's own model is one
server per process, with several services registered on it, and the starter
follows that: the starter decides where the server listens and what it is
called; the application's `Server` bean builds the server, supplies its native
options and registers its services. Design notes live in the package docs
(`go doc go-spring.org/starter-kitex`).

## Quick start

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}
```

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-service
```

## Configuration

### `spring.kitex` — the server

| Key | Default | Description |
| --- | --- | --- |
| `spring.kitex.addr` | — (required) | listen address `host:port`; the server does not exist without it |
| `spring.kitex.name` | `kitex` | service name in the native basic info |
| `spring.kitex.compatible-unary-middleware` | `false` | turn on `server.WithCompatibleMiddlewareForUnary`, which thrift-generated services expect |
| `spring.kitex.tls.enabled` | `false` | serve TLS: the listener is bound on `addr` at construction, wrapped as a TLS listener and handed to kitex; the transport switches to gonet, the one that accepts from a `tls.Listener` |
| `spring.kitex.tls.cert-file` / `spring.kitex.tls.key-file` | — (required with `tls.enabled`) | the server pair, PEM; a handshake cannot complete without it |
| `spring.kitex.tls.ca-file` | (empty) | bundle of CAs trusted to sign client certificates; setting it requires and verifies client certificates (mutual TLS) |
| `spring.kitex.tls.server-name`, `spring.kitex.tls.insecure-skip-verify` | (empty) / `false` | client-side knobs of the shared block; no effect on the server |

The server bean is named `kitex`.

Kitex has no runtime config-file format, and the starter mirrors none of its
native `server.Option` values as keys except the two above. Everything beyond
them is a native option the application hands to `NewInstance` inside its
`Server` bean.

## Building the server

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once with the family name and `Config`, and returns the server
ready to serve; the starter wraps it as the `ServerStarter`, which owns the
lifecycle. The process requires exactly one `Server` bean, named `kitex`;
without one the process fails validation. There is no selection key. The
bundled `NewInstance` — the standard assembly, `Config.ServerOptions` only, no
service registered — is not registered as a bean; an application's `Server`
bean calls it inside `Build` and registers its services on `Instance.Server`.
Because `Server` is a bean type, it injects whatever the services need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance(config)`, then register services on
  `Instance.Server`. A process that serves several Kitex services registers
  them all from the one bean. This is the quick-start shape.
- **REPLACE the option list.** Options exist only when the server is built, so
  a `Server` bean that needs native `server.Option`s — registries, tracers,
  suites, middleware, message limits — calls `NewInstance(config, opts...)`
  with them (they follow the configured ones), then registers its services on
  the result. TLS is a key: `NewInstance` turns the `tls` block into a
  `tls.Listener` through `server.WithListener` and switches to the gonet
  transport, because the default netpoll transport reads the socket's fd
  directly and cannot see the TLS layer. A `Server` bean that sets its own
  transport factories after these options must make that switch itself. A
  bean may still wrap its own listener the native way
  ([examples/tls](examples/tls/)); with the block off, nothing changes.

Per-process differences live in `Config`. Never branch on `name` inside a
`Server` bean — `scripts/check-driver-name.sh` rejects it.

## Examples

Every example is its own module and self-asserts with a real Kitex client.

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | one server and one generated Echo service: a `Server` bean takes the configured options, adds none, and registers the service |
| [`examples/protobuf`](examples/protobuf/) | a protobuf-generated service serves both protobuf transports on one port — KitexProtobuf and gRPC — and the client picks per call with `client.WithTransportProtocol` |
| [`examples/generic`](examples/generic/) | a generic client with no stubs: it parses the Thrift IDL at runtime and calls the plain thrift server by method name with a JSON body |
| [`examples/middleware`](examples/middleware/) | native middleware on both sides of the call: three server middlewares in the `Server` bean show the nesting order, a value passed to the handler through the context, and a request answered without the handler; one client middleware |
| [`examples/retry`](examples/retry/) | client-side failure retry with a per-call `callopt.WithRetryPolicy`: three attempts for a failing call and exactly one when no policy is given |
| [`examples/stream`](examples/stream/) | server, client and bidirectional Thrift streams over TTHeaderStreaming, with stream middleware on both sides |
| [`examples/tls`](examples/tls/) | TLS as native options: a `tls.NewListener` plus the gonet transport on the server, a TLS dialer plus gonet on the client; a plaintext client is rejected |
| [`examples/naming-consul`](examples/naming-consul/) | Consul discovery: `server.WithRegistry` registers the instance, `client.WithResolver` reaches it by name, and stopping the native server deregisters it (needs docker) |
| [`examples/observability`](examples/observability/) | `monitor-prometheus` counts calls and serves them on its own endpoint; the `obs-opentelemetry` suites export spans to Jaeger, where the self-test reads them back (needs docker) |

## Lifecycle

An unresolvable `addr` or an error from the `Server` fails at construction. `Run`
serves after the readiness signal; Kitex binds its listener inside `Run`, so a port
conflict surfaces there — unless `tls.enabled` is on, in which case the listener is
bound at construction and `Instance.Addr` is the bound address. `Stop` calls the
native `Stop` and makes `Run` return.

## Limits worth knowing

- **No built-in registry or observability.** The starter builds a bare native
  server. Registration, tracing, metrics, access logs and governance are native
  `server.Option`s the application hands to `NewInstance` in its `Server` bean.
- **Service registration belongs to the application.** The standard assembly
  registers no service; what the server serves is what the `Server` bean
  registers on `Instance.Server`.
- **Thrift-generated code belongs to the application.** `kitex_gen/` and the
  `kitex`/`thriftgo` generators are the application's toolchain.
- **One server per process.** Kitex's official model is a single server with
  several services; multi-instance load balancing needs several processes.
- **`Stop` is one-shot and needs `Run` first.** Kitex's `Stop` only acts on a
  server whose `Run` has bound its listener, which is the Go-Spring lifecycle
  order.
