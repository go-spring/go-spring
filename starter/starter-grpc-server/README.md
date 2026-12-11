# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` turns each `${spring.grpc.<name>}` entry into one gRPC server bean exported as a
`gs.Server`. The starter registers no service and installs no interceptor or middleware: a
`Driver` owns the whole assembly. The bundled `DefaultDriver` is the standard assembly (a bare `grpc.Server` built from the entry's config);
the application provides its own `Driver` bean when it wants to register services or add
native options.

```go
import StarterGRPCServer "starter-grpc-server"

type apiDriver struct{}

func (apiDriver) CreateServer(_ context.Context, _ string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	svr := grpc.NewServer(append(opts, grpc.ChainUnaryInterceptor(loggingInterceptor))...)
	proto.RegisterEchoServiceServer(svr, &EchoService{})
	return StarterGRPCServer.NewServer(c.Addr, svr), nil
}

func init() {
	gs.Provide(func() StarterGRPCServer.Driver { return apiDriver{} }).Name("grpcApiDriver")
}
```

```properties
spring.grpc.api.addr=:9494
spring.grpc.api.driver=grpcApiDriver
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.grpc.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.grpc.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.grpc.<name>.addr` | — (required) | Listen address; the instance does not exist without it |
| `spring.grpc.<name>.connection-timeout` | `0` | Connection timeout (`0` keeps the gRPC default) |
| `spring.grpc.<name>.max-recv-msg-size` | `0` | Maximum inbound message size in bytes (`0` keeps the gRPC default) |
| `spring.grpc.<name>.max-send-msg-size` | `0` | Maximum outbound message size in bytes (`0` keeps the gRPC default) |
| `spring.grpc.<name>.max-concurrent-streams` | `0` | Maximum concurrent streams per connection (`0` keeps the gRPC default) |
| `spring.grpc.<name>.keepalive.time` | `0` | Keepalive ping interval |
| `spring.grpc.<name>.keepalive.timeout` | `0` | Keepalive ping timeout |
| `spring.grpc.<name>.keepalive.max-connection-idle` | `0` | Idle connection age before close |
| `spring.grpc.<name>.keepalive.max-connection-age` | `0` | Maximum connection age before close |
| `spring.grpc.<name>.tls.enabled` | `false` | Serve TLS |
| `spring.grpc.<name>.tls.cert-file` | | Server certificate |
| `spring.grpc.<name>.tls.key-file` | | Server private key |
| `spring.grpc.<name>.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then register services and install interceptors on `Server.GRPC()`.
- **Replace**: call `Config.ServerOptions` for the transport options, append your own, build the `grpc.Server` and return it through `StarterGRPCServer.NewServer(addr, server)`.

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then register services and install interceptors on `Server.GRPC()`.
- **Replace**: call `Config.ServerOptions` for the transport options, append your own, build the `grpc.Server` and return it through `StarterGRPCServer.NewServer(addr, server)`.

## Lifecycle

A bad TLS block fails at construction. `Run` binds the listener immediately (a port conflict fails startup) and serves after the readiness signal; `Stop` drains in-flight RPCs with `grpc.Server.GracefulStop`.

## What lives in the application

Recovery, tracing, metrics, access logs, the `grpc_health_v1` service, validation, governance (rate limiting, fault injection) and load-test identification are not built in. Add them in your Driver.
