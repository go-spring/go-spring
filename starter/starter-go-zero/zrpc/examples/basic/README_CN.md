# starter-go-zero/zrpc 示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero zrpc server，遵循 starter 的模型：原生 `RpcServerConf` 文件拥有
全部原生字段，entry 拥有 endpoint，`Server` bean 注册服务并只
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

**2. Server bean 是被注入的 bean。** 它的构造函数拿到 handler bean，它的 `Build`
调 `NewInstance` 并交上一个注册服务的 registrar。zrpc 在 server 启动时才构建
*grpc.Server，所以注册是交给 `NewInstance` 的 `ServiceRegistrar`，不是在 `Build`
里运行的代码：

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

**3. Server bean 用于原生 gRPC 选项，不是配置。** 这里它加了一个给每个响应
打 `x-instance` 的 unary 拦截器和一个 4 MiB 接收上限，都是交给 `NewInstance`
的 `grpc.ServerOption`。

**4. Health 是原生的。** `Health: true` 让 zrpc 自己注册
`grpc.health.v1.Health`；示例的 `Server` bean 不能再注册一次。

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
spring.go-zero-zrpc.config-file=conf/greet.yaml
```

## 冒烟测试

```bash
./check.sh
```

无需外部服务。
