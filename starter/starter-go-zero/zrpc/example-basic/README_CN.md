# starter-go-zero/zrpc 示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero zrpc server。`OptionsFunc` 调整原生 `RpcServerConf` 并返回原生
`grpc.ServerOption`；`RegisterFunc` 注册服务。应用用真实 gRPC 调用自断言，失败时非零退出。

## 演示什么

**1. 两个扩展点都是 bean。** `OptionsFunc` 设置 starter 不绑定的字段，并贡献 unary 拦截器和
server option；`RegisterFunc` 注入 handler bean 并注册服务：

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		conf.Health = true   // starter 只绑定 addr 和 name
		conf.Timeout = 2000
		return []grpc.ServerOption{
			grpc.ChainUnaryInterceptor(instanceInterceptor("api")),
			grpc.MaxRecvMsgSize(4 << 20),
		}, nil
	}
})
gs.Provide(func(g *Greeter) StarterGoZeroZRPC.RegisterFunc {
	return func(s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: g})
		return nil
	}
})
```

**2. 一个 server，两个键。** `addr` 是唯一必填键；`name` 覆盖 `go-zero` 默认值：

```properties
spring.go-zero-zrpc.addr=0.0.0.0:8081
spring.go-zero-zrpc.name=greet-rpc
```

**3. 不需要 protoc。** 示例用手写 `grpc.ServiceDesc` 声明服务，形状与生成代码一致，消息用
well-known 的 `wrapperspb.StringValue`。真实项目换成 `goctl` 生成的代码即可。

**4. 业务错误是 gRPC status code。** 空名字返回 `codes.InvalidArgument`；字面量 `refuse`
返回 `codes.FailedPrecondition`。客户端两者都断言。

**5. 原生 health。** `conf.Health = true` 让 zrpc 注册 `grpc.health.v1.Health`；测试检查
`SERVING`。starter 映射的 conf 把 `Health` 留在零值，所以这是 OptionsFunc 的决定。

**6. 优雅停机。** `check.sh` 以 manual 模式启动二进制，发送 `SIGTERM`，要求进程退出 0 且
监听器关闭。Go-Spring 的 `Stop` 执行 go-zero 的进程级 shutdown 阶段，对进程内每个 zrpc server
调用 `GracefulStop`。

## 手写服务

| 项 | 值 |
| --- | --- |
| 服务名 | `example.v1.Greeter` |
| 方法 | `/example.v1.Greeter/Greet` |
| 请求 / 响应 | `google.protobuf.StringValue` |
| 成功 | `"Hi, <name>"` |
| `""` | `codes.InvalidArgument` |
| `"refuse"` | `codes.FailedPrecondition` |

## 手工验证

终端 1：

```bash
cd starter/starter-go-zero/zrpc/example-basic
go run . -manual
```

终端 2：

```bash
# 原生 health 服务
grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}

# 示例自己的服务；真实项目调用生成的客户端 stub
grpcurl -plaintext -d '{"value":"world"}' localhost:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例（应用断言问候、拦截器头、health 和两条错误路径），再以 manual 模式
重复进程，断言 `SIGTERM` 优雅停机。退出码 0 表示通过；不需要外部服务。
