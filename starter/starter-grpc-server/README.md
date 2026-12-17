# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` turns each `${spring.grpc.<name>}` entry into one gRPC server bean exported
as a `gs.Server`. The starter owns the server lifecycle (listener, graceful stop) and exports
the standard assembly of the `*grpc.Server` (sizes, keepalive, TLS); the application's `Driver`
bean builds each server and registers its services.

```go
import StarterGRPCServer "go-spring.org/starter-grpc-server"

type apiDriver struct{ svc *EchoService }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	s, err := StarterGRPCServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	proto.RegisterEchoServiceServer(s.GRPC(), d.svc)
	return s, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterGRPCServer.Driver { return &apiDriver{svc} }).Name("api")
}
```

```properties
spring.grpc.api.addr=:9494
spring.grpc.api.driver=api
```

## Configuration

Family level, under `spring.grpc`:

| Key | Default | Description |
| --- | --- | --- |
| `default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses. Set it once in a baseline instead of on every entry |

Per instance, under `spring.grpc.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `driver` | `spring.grpc.default-driver` | Name of the `Driver` bean that assembles this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address; the instance does not exist without it |
| `connection-timeout` | `0` | Connection timeout (`0` keeps the gRPC default) |
| `max-recv-msg-size` | `0` | Maximum inbound message size in bytes (`0` keeps the gRPC default) |
| `max-send-msg-size` | `0` | Maximum outbound message size in bytes (`0` keeps the gRPC default) |
| `max-concurrent-streams` | `0` | Maximum concurrent streams per connection (`0` keeps the gRPC default) |
| `keepalive.time` | `0` | Keepalive ping interval |
| `keepalive.timeout` | `0` | Keepalive ping timeout |
| `keepalive.max-connection-idle` | `0` | Idle connection age before close |
| `keepalive.max-connection-age` | `0` | Maximum connection age before close |
| `tls.enabled` | `false` | Serve TLS |
| `tls.cert-file` | | Server certificate |
| `tls.key-file` | | Server private key |
| `tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

## Building the server

`Driver` is the only code seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server ready
to serve. The starter registers the bundled `DefaultDriver` — a bare `*grpc.Server` with
[Config.ServerOptions] applied — unconditionally, and it registers no service. An application
contributes its own `Driver` bean and the entry's `driver` key selects it. Because the driver is
a bean, it injects whatever the services need.

Two customization shapes:

- **ADD to the default.** Call `DefaultDriver{}.CreateServer`, then register services on
  `Server.GRPC()`. Services can be registered until Serve starts, so this covers them.
- **REPLACE.** Options exist only when the `*grpc.Server` is built, so a driver that adds
  interceptors or other `grpc.ServerOption`s calls `Config.ServerOptions`, appends its own,
  builds the `*grpc.Server` and wraps it with `NewServer`:

```go
func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, grpc.ChainUnaryInterceptor(loggingInterceptor))
	s := StarterGRPCServer.NewServer(name, c.Addr, grpc.NewServer(opts...))
	proto.RegisterEchoServiceServer(s.GRPC(), d.svc)
	return s, nil
}
```

Per-server differences live in `Config`; a server with different services is a different
`Driver` bean. Never branch on `name` inside a driver — `scripts/check-driver-name.sh` rejects
it. An entry that resolves to `DefaultDriver` comes up with no service registered: visible
rather than silent, and what an entry with an empty `driver` and no driver of its own gets.

## Lifecycle

A bad TLS block fails at construction. `Run` binds the listener immediately (a port conflict
fails startup) and serves after the readiness signal; `Stop` drains in-flight RPCs with
`grpc.Server.GracefulStop`.

## What lives in the application

Recovery, tracing, metrics, access logs, the `grpc_health_v1` service, validation, governance
(rate limiting, fault injection) and load-test identification are not built in. Register
services in your `Driver`; install interceptors and other build-time options there too, through
the REPLACE shape.
