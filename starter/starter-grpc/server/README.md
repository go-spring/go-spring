# starter-grpc/server

[English](README.md) | [中文](README_CN.md)

Runs gRPC servers inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they size, time out and keep alive
connections; the application's `Server` bean builds each server and registers its services.
Design notes live in the package docs (`go doc go-spring.org/starter-grpc/server`).

## Quick start

```go
type apiServer struct{ svc *EchoService }

func (s *apiServer) Build(ctx context.Context, name string, config StarterGRPCServer.Config, runtime *inbound.Runtime) (*StarterGRPCServer.Instance, error) {
	instance, err := StarterGRPCServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	proto.RegisterEchoServiceServer(instance.GRPC, s.svc)
	return instance, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterGRPCServer.Server { return &apiServer{svc} }).Name("api")
}
```

```properties
spring.grpc.api.addr=:9494
```

## Configuration

### `spring.grpc.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.grpc.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.grpc.<name>.connection-timeout` | `0` | connection timeout (`0` keeps the gRPC default) A negative value is rejected at bind time. |
| `spring.grpc.<name>.max-recv-msg-size` | `0` | maximum inbound message size in bytes (`0` keeps the gRPC default) A negative value is rejected at bind time. |
| `spring.grpc.<name>.max-send-msg-size` | `0` | maximum outbound message size in bytes (`0` keeps the gRPC default) A negative value is rejected at bind time. |
| `spring.grpc.<name>.max-concurrent-streams` | `0` | maximum concurrent streams per connection (`0` keeps the gRPC default) |
| `spring.grpc.<name>.keepalive.time` | `0` | keepalive ping interval A negative value is rejected at bind time. |
| `spring.grpc.<name>.keepalive.timeout` | `0` | keepalive ping timeout A negative value is rejected at bind time. |
| `spring.grpc.<name>.keepalive.max-connection-idle` | `0` | idle connection age before close A negative value is rejected at bind time. |
| `spring.grpc.<name>.keepalive.max-connection-age` | `0` | maximum connection age before close A negative value is rejected at bind time. |
| `spring.grpc.<name>.tls.enabled` | `false` | serve TLS |
| `spring.grpc.<name>.tls.cert-file` | | server certificate |
| `spring.grpc.<name>.tls.key-file` | | server private key |
| `spring.grpc.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The `Server` bean is named `<name>`, and the `gs.Server` the starter exports is named
`grpc.<name>`.

The starter builds a bare `grpc.NewServer`: it registers no service and installs no interceptor.
Everything the server serves is the application's.

## Building the server

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.grpc.<name>` requires exactly one `Server` bean, named
`<name>`; an entry without one fails construction. There is no selection key. The bundled
`NewInstance` — the standard assembly of a `*grpc.Server` with `Config.ServerOptions` applied:
sizes, timeouts, keepalive, TLS — is not registered as a bean; an application's `Server` bean
calls it inside `Build` and registers services on `Instance.GRPC`. Because `Server` is a bean
type, it injects whatever the services need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then register services on `Instance.GRPC`, the
  same `grpc.ServiceRegistrar` a native gRPC server exposes. Services can be registered until
  `Serve` starts, so registering them needs nothing more. This is the quick-start shape.
- **REPLACE.** Options exist only when the `*grpc.Server` is built, so a `Server` bean that
  adds interceptors or other `grpc.ServerOption`s calls `Config.ServerOptions`, appends its
  own, builds the `*grpc.Server` and returns its own `Instance`:

```go
func (s *apiServer) Build(ctx context.Context, name string, config StarterGRPCServer.Config, runtime *inbound.Runtime) (*StarterGRPCServer.Instance, error) {
	opts, err := config.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, grpc.ChainUnaryInterceptor(loggingInterceptor))
	instance := &StarterGRPCServer.Instance{Addr: config.Addr, GRPC: grpc.NewServer(opts...)}
	proto.RegisterEchoServiceServer(instance.GRPC, s.svc)
	return instance, nil
}
```

Per-server differences live in `Config`; a server with different services is a different
`Server` bean. Never branch on `name` inside a `Server` bean —
`scripts/check-driver-name.sh` rejects it.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic/`](examples/basic/) | one server, one `Server` bean: the application's `EchoService` and the standard `grpc_health_v1` service registered on `Instance.GRPC`, with message-size caps and keepalive set in the entry |

## Lifecycle

A misconfigured TLS block or an error from the `Server` fails at construction. `Run` binds
the listener immediately — a port conflict fails at startup — and serves after the readiness
signal. `Stop` drains in-flight RPCs through `grpc.Server.GracefulStop`, so the listener is
released when the server stops.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, metrics, interceptors, access logs, validation,
  the `grpc_health_v1` service and governance belong to the application's `Server`, which
  means them; `grpc.NewServer` gets only `Config.ServerOptions`, so no service is registered
  and no interceptor is installed unless the application adds it.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **`ca-file` means mTLS.** Setting it requires and verifies client certificates; leave it empty
  for plain TLS.
- **Options are server-wide.** They are properties of the `*grpc.Server` the standard assembly
  builds; a server that replaces the assembly owns them.
