# starter-go-zero/zrpc Example

[English](README.md) | [中文](README_CN.md)

One go-zero zrpc server following the starter's model: a native
`RpcServerConf` file owns every native field, the entry owns the endpoint, and
a `Server` bean registers the service and carries only native
`grpc.ServerOption` values.

## What it teaches

**1. Native configuration stays native.** `conf/greet.yaml` is loaded by
go-zero's own `conf.Load`, so `Health`, `Timeout` and the rest of
`RpcServerConf` use go-zero's keys:

```yaml
Name: greet-rpc
Mode: dev
ListenOn: 127.0.0.1:8081
Timeout: 2000
Health: true
```

The file must be loadable on its own; `spring.go-zero-zrpc.addr` replaces
`ListenOn`.

**2. The Server bean is an injected bean.** Its constructor takes the handler
bean, and its `Build` calls `NewInstance` with a registrar that registers the
service. zrpc builds the *grpc.Server when the server starts, so the
registration is a `ServiceRegistrar` handed to `NewInstance`, not code that
runs in `Build`:

```go
gs.Provide(func(g *Greeter) StarterGoZeroZRPC.Server { return &apiServer{g: g} }).Name("go-zero-zrpc")

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	register := func(_ string, s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
		return nil
	}
	return StarterGoZeroZRPC.NewInstance(config, nil, register,
		grpc.ChainUnaryInterceptor(instanceInterceptor("api")),
		grpc.MaxRecvMsgSize(4<<20),
	)
}
```

**3. The Server bean is for native gRPC options, not configuration.** Here it
adds a unary interceptor that stamps `x-instance` on every reply and a 4 MiB
receive limit, both as `grpc.ServerOption` values handed to `NewInstance`.

**4. Health is native.** `Health: true` makes zrpc register
`grpc.health.v1.Health` itself; the example's own `Server` bean must not
register it again.

**5. Business errors are gRPC status codes.** `status.Error(codes.InvalidArgument,
...)` and `codes.FailedPrecondition` reach the caller unchanged.

## What the self-test asserts

- `Greet("world")` returns `Hi, world` and carries `x-instance: api`;
- the native health service answers `SERVING`;
- the empty-name and `refuse` calls arrive as `InvalidArgument` and
  `FailedPrecondition`;
- the process stops gracefully and the port is released.

## Configuration

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=conf/greet.yaml
```

## Smoke test

```bash
./check.sh
```

No external service is needed.
