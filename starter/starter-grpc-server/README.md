# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` turns each `${spring.grpc.<name>}` entry into one gRPC server bean exported
as a `gs.Server`. The starter owns the server lifecycle (listener, sizes, keepalive, TLS) and
builds the `*grpc.Server`; the application supplies a `RegisterFunc` bean that registers its
services, and an optional `OptionsFunc` bean for options that only exist at construction
(interceptors and the like).

```go
import StarterGRPCServer "go-spring.org/starter-grpc-server"

func init() {
	gs.Provide(func(svc *EchoService) StarterGRPCServer.RegisterFunc {
		return func(name string, s *StarterGRPCServer.Server) error {
			proto.RegisterEchoServiceServer(s.GRPC(), svc)
			return nil
		}
	})
}
```

```properties
spring.grpc.api.addr=:9494
```

A single `RegisterFunc` bean serves every instance; dispatch on the `name` it is handed when
they differ. Without a `RegisterFunc` bean the starter creates no server.

## Configuration

Per instance, under `spring.grpc.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that registers this instance's services. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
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

## Registering services

`RegisterFunc` receives the live `*Server` and registers services on `Server.GRPC()`. The
transport options from `Config` (sizes, keepalive, TLS) are already applied to that
`*grpc.Server`, owned by the starter.

### Construction options

Interceptors and any other `grpc.ServerOption` must exist when the server is built, so they
belong to `OptionsFunc`, not `RegisterFunc`. `OptionsFunc` is injected optionally (`TagArg("?")`),
so when none is registered no extra options are passed. The returned options are
appended after the ones derived from `Config`:

```go
gs.Provide(func() StarterGRPCServer.OptionsFunc {
	return func(c StarterGRPCServer.Config) ([]grpc.ServerOption, error) {
		return []grpc.ServerOption{grpc.ChainUnaryInterceptor(loggingInterceptor)}, nil
	}
})
```

An error from `OptionsFunc` stops construction.

## Lifecycle

A bad TLS block fails at construction. `Run` binds the listener immediately (a port conflict
fails startup) and serves after the readiness signal; `Stop` drains in-flight RPCs with
`grpc.Server.GracefulStop`.

## What lives in the application

Recovery, tracing, metrics, access logs, the `grpc_health_v1` service, validation, governance
(rate limiting, fault injection) and load-test identification are not built in. Register
services in your `RegisterFunc`; install interceptors and other build-time options in your
`OptionsFunc`.
