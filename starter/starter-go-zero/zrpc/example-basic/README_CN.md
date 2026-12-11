# starter-go-zero/zrpc 示例

[English](README.md) | [中文](README_CN.md)

同一个 go-zero zrpc server 的两个实例，都通过各自 `driver` 键点名的 `Driver` bean 装配。
zrpc 没有注册服务的句柄，所以 Driver 走替换式：它拿着 register 回调把 server 建出来。应用会对
两个实例发真实 gRPC 调用并自断言，失败以非零码退出。

## 它讲了什么

**1. Driver 是注入的 bean，而且它替换整个装配。** 它调原生 `RpcServerConf`，用
`zrpc.MustNewServer(conf, register)` 建 server，然后在 starter 启动它之前使用原生扩展点：

```go
conf := c.RpcServerConf()
conf.Health = true   // starter 只绑定 addr、name 和 driver
conf.Timeout = 2000

svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
	s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.greeter})
})
svr.AddUnaryInterceptors(instanceInterceptor(name)) // 原生拦截器
svr.AddOptions(grpc.MaxRecvMsgSize(4 << 20))        // 原生 grpc.ServerOption
return StarterGoZeroZRPC.NewServer(c, svr), nil
```

**2. 两个实例，一个 Driver，用 name 区分。** unary 拦截器把条目的名字写进响应头，测试因此能
证明每次调用确实到了它拨号的那个实例：

```properties
spring.go-zero-zrpc.api.driver=apiDriver
spring.go-zero-zrpc.api.addr=0.0.0.0:8081
spring.go-zero-zrpc.api.name=greet-rpc

spring.go-zero-zrpc.admin.driver=apiDriver
spring.go-zero-zrpc.admin.addr=0.0.0.0:8082
spring.go-zero-zrpc.admin.name=greet-rpc-admin
```

**3. 没有 protoc 步骤。** 示例用手写的 `grpc.ServiceDesc` 声明服务——和生成代码同一形状——消息
用 well-known 的 `wrapperspb.StringValue`。真实项目换成 `goctl` 生成的代码即可。

**4. 业务错误就是 gRPC status code。** 空名字返回 `codes.InvalidArgument`；名字字面量 `refuse`
返回 `codes.FailedPrecondition`。客户端两条都断言。

**5. 原生健康检查。** `conf.Health = true` 让 zrpc 注册 `grpc.health.v1.Health`，测试断言
`SERVING`。starter 映射出的 conf 里 `Health` 是零值，是否打开由 Driver 决定。

**6. 优雅停机。** `check.sh` 以 manual 模式再跑一次二进制，发 `SIGTERM`，要求进程以 0 退出且
监听器已关闭。Go-Spring 的 `Stop` 执行 go-zero 的进程级 shutdown 阶段，对进程内每个 zrpc
server 调 `GracefulStop`。

## 手写服务

| 项 | 值 |
| --- | --- |
| 服务名 | `example.v1.Greeter` |
| 方法 | `/example.v1.Greeter/Greet` |
| 请求 / 响应 | `google.protobuf.StringValue` |
| 成功 | `"Hi, <name>"` |
| `""` | `codes.InvalidArgument` |
| `"refuse"` | `codes.FailedPrecondition` |

## 手动测试

终端 1，启动两个实例并保持运行：

```bash
cd starter/starter-go-zero/zrpc/example-basic
go run . -manual
```

终端 2：

```bash
# api 实例上的原生健康服务
grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}

# 示例的服务；真实项目调用生成的客户端桩
grpcurl -plaintext -d '{"value":"world"}' localhost:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

验证完毕后按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例（应用自断言两个实例、健康检查和两条错误路径），然后再以 manual
模式跑一次，断言 `SIGTERM` 是优雅停机。退出码 0 表示通过；不需要任何外部服务。
