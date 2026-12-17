# starter-go-zero/zrpc 示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero zrpc server，遵循 starter 的模型：原生 `RpcServerConf` 文件拥有
全部原生字段，entry 拥有 endpoint，`Driver` 注册服务，`Driver` 只
承载原生 `grpc.ServerOption`。

## 讲了什么

**1. 原生配置归原生。** `conf/greet.yaml` 由 go-zero 自己的 `conf.Load` 加载，
`Health`、`Timeout` 等 `RpcServerConf` 字段都用 go-zero 的 key：

```yaml
Name: greet-rpc
Mode: dev
ListenOn: 127.0.0.1:8081
Timeout: 2000
Health: true
```

文件必须可独立加载；`spring.go-zero-zrpc.addr` 覆盖 `ListenOn`。

**2. Driver 接收服务名。** 它的构造函数注入 handler bean：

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

**3. Driver 用于原生 gRPC 选项，不是配置。** 这里它加了一个给每个响应
打 `x-instance` 的 unary 拦截器和一个 4 MiB 接收上限：

```go
// options is the native option list the server is built with.
func (d *apiDriver) options(c StarterGoZeroZRPC.Config) ([]grpc.ServerOption, error) {
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(instanceInterceptor("api")),
		grpc.MaxRecvMsgSize(4 << 20),
	}, nil
}
```

**4. Health 是原生的。** `Health: true` 让 zrpc 自己注册
`grpc.health.v1.Health`；示例的 `Driver` 不能再注册一次。

**5. 业务错误就是 gRPC status code。**
`status.Error(codes.InvalidArgument, ...)` 与 `codes.FailedPrecondition`
原样到达调用方。

## 自断言内容

- `Greet("world")` 返回 `Hi, world`，并携带 `x-instance: api`；
- 原生 health 服务返回 `SERVING`；
- 空 name 与 `refuse` 分别以 `InvalidArgument`、`FailedPrecondition` 到达；
- 进程优雅停止且端口释放。

## 配置

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.driver=api
spring.go-zero-zrpc.config-file=conf/greet.yaml
```

## 冒烟测试

```bash
./check.sh
```

无需外部服务。
