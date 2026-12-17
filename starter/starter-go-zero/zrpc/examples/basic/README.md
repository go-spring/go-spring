# starter-go-zero/zrpc Example

[English](README.md) | [中文](README_CN.md)

One go-zero zrpc server following the starter's model: a native
`RpcServerConf` file owns every native field, the entry owns the endpoint, a
`Driver` registers the service, and `Driver` carries only native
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

**2. The Driver receives the service name.** Its constructor injects the
handler bean:

```go
gs.Provide(func(g *Greeter) StarterGoZeroZRPC.Driver { return &apiDriver{g: g} }).Name("api")

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	opts, _ := d.options(c)
	// zrpc builds the *grpc.Server when the server starts, so the registration
	// is a function handed to NewServer, not code that runs here.
	register := func(_ string, s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
		return nil
	}
	return StarterGoZeroZRPC.NewServer(c, nil, register, opts...)
}
```

**3. Driver is for native gRPC options, not configuration.** Here it adds
a unary interceptor that stamps `x-instance` on every reply and a 4 MiB receive
limit:

```go
// options is the native option list the server is built with.
func (d *apiDriver) options(c StarterGoZeroZRPC.Config) ([]grpc.ServerOption, error) {
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(instanceInterceptor("api")),
		grpc.MaxRecvMsgSize(4 << 20),
	}, nil
}
```

**4. Health is native.** `Health: true` makes zrpc register
`grpc.health.v1.Health` itself; the example's own `Driver` must not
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
spring.go-zero-zrpc.driver=api
spring.go-zero-zrpc.config-file=conf/greet.yaml
```

## Smoke test

```bash
./check.sh
```

No external service is needed.
