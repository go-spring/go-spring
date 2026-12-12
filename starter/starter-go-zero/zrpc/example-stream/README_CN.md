# starter-go-zero/zrpc 流式示例

[English](README.md) | [中文](README_CN.md)

一个手写的 `grpc.ServiceDesc`，里面装一个服务端流方法和一个客户端流方法，通过应用的
`RegisterFunc` 注册。客户端直接用 `grpc.ClientConn.NewStream`——没有生成桩——应用断言两个流的
有序回包和正常结束。

## 它讲了什么

**1. 流放在 `grpc.ServiceDesc.Streams` 里。** 每个 `grpc.StreamDesc` 声明方法名和哪个方向带消息；
客户端把与之匹配的 desc 传给 `NewStream`。

```go
var numbersServiceDesc = grpc.ServiceDesc{
	ServiceName: "example.v1.Numbers",
	HandlerType: (*numbersServer)(nil),
	Streams: []grpc.StreamDesc{
		{StreamName: "Count", Handler: countHandler, ServerStreams: true},
		{StreamName: "Sum", Handler: sumHandler, ClientStreams: true},
	},
}
```

| 模式 | 方法 | 服务端 | 客户端 |
| --- | --- | --- | --- |
| 服务端流 | `/example.v1.Numbers/Count` | 先 `RecvMsg` 取唯一请求，循环 `SendMsg`，返回即结束流 | `SendMsg`、`CloseSend`，循环 `RecvMsg` 直到 `io.EOF` |
| 客户端流 | `/example.v1.Numbers/Sum` | 循环 `RecvMsg` 直到 `io.EOF`，然后 `SendMsg` 一次 | 循环 `SendMsg`、`CloseSend`，再 `RecvMsg` 取答案 |

**2. 服务端拿到的是 `*grpc.ServerStream`。** 流式 handler 收到的不是已经解码的请求，而是流本身：
服务端流 handler 先用 `RecvMsg` 解出唯一的请求（见 `countHandler`），客户端流 handler 把流交给
服务，由服务自己读。

**3. 裸客户端。** 没有桩、没有反射：`conn.NewStream(ctx, &grpc.StreamDesc{...}, method)` 返回一个
支持 `SendMsg` / `RecvMsg` 的 `grpc.ClientStream`。

```go
stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/example.v1.Numbers/Count")
stream.SendMsg(wrapperspb.Int32(5))
stream.CloseSend()
for {
	response := new(wrapperspb.Int32Value)
	err := stream.RecvMsg(response)
	if err == io.EOF { // 正常结束；用普通比较，不用 errors.Is
		break
	}
	// ...
}
```

**4. 两个扩展点 bean 负责装配。** `Config.RpcServerConf()` 只填地址和名字，其余原生字段由
`OptionsFunc` 决定，服务由 `RegisterFunc` 注册：

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		conf.Health = true   // starter 只绑定 addr 和 name
		conf.Timeout = 2000
		return nil, nil
	}
})
gs.Provide(func() StarterGoZeroZRPC.RegisterFunc {
	return func(s *grpc.Server) error {
		s.RegisterService(&numbersServiceDesc, &numbersService{})
		return nil
	}
})
```

流式本身不需要任何 `RpcServerConf` 字段：上面的中间件和超时设置只作用于一元调用。

**5. 没有 protoc 步骤。** 服务手写声明——和生成代码同一形状——消息用 well-known 的
`wrapperspb.Int32Value` 顶替。真实项目换成 `goctl` 生成的代码即可。

## 代码结构

- `service.go`：手写的 `grpc.ServiceDesc`、两个流 handler 和服务实现
- `main.go`：`OptionsFunc`/`RegisterFunc`、裸客户端自断言，以及等待 server 起来的重试
- `conf/app.properties`：一个 `spring.go-zero-zrpc` 配置块

## 手动测试

```bash
go run . -manual
```

服务会一直运行在 `127.0.0.1:8081`，按 `Ctrl+C` 退出。这里没有生成桩也没有反射，所以 `./check.sh`
就是可执行的客户端；任何知道 `example.v1.Numbers` 的 gRPC 客户端也可以调用
`/example.v1.Numbers/Count` 或 `/example.v1.Numbers/Sum`。

## 冒烟测试

```bash
./check.sh
```

应用断言 `Count(5)` 按序返回 `1 2 3 4 5` 后正常关闭，`Sum(1..10)` 先回 `55` 再收到干净的
`io.EOF`。退出码 0 表示通过；不需要任何外部服务。
