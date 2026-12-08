# starter-trpc

[English](README.md) | [中文](README_CN.md)

`starter-trpc` 把 tRPC server 接到 Go-Spring 的 server 生命周期上。它是 component 而不是叶子 starter：
不声明 `init()`、不注册 bean、不装日志桥、不带任何 filter。应用用 `StarterTRPC.NewServer` 构造
server，传入注册服务的 `ServiceRegister`，然后自己把结果导出为 `gs.Server`。server 由程序化的
`trpc.Config` 构造，没有 `trpc_go.yaml`。

```go
import StarterTRPC "go-spring.org/starter-trpc"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.trpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.trpc.server.addr"))
}

// NewServer 从 ${spring.trpc.server} 构造 server 并注册服务。
func NewServer(cfg StarterTRPC.Config) (*StarterTRPC.Server, error) {
	return StarterTRPC.NewServer(cfg, registerServices)
}

// registerServices 拥有整个 server：先 filter，再服务。
func registerServices(s *server.Server) {
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{})
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.trpc.server.addr` | —（必填） | 监听地址，拆成 tRPC 的 IP/Port；不配置则 server 不启动 |
| `spring.trpc.server.name` | `trpc.helloworld.greet.GreetService` | tRPC 全限定服务名；必须与生成的客户端 stub 的 callee 一致 |
| `spring.trpc.server.network` | `tcp` | 监听网络 |
| `spring.trpc.server.protocol` | `trpc` | 线协议 |

## 生命周期

`NewServer` 校验地址、构造 `trpc.Config`、用 `trpc.NewServerWithConfig` 创建 server，并在构造期执行
注册函数。`Run` 在收到就绪信号后于 goroutine 中调用 `Serve` 并等待 server 退出； `Stop` 用
`server.Close(nil)` 关闭 server（解除 `Serve` 阻塞）并让 `Run` 返回。

## 哪些东西归应用

恢复、链路追踪、指标、治理（限流、放火）、压测流量识别以及 tRPC 日志路由都不内置。需要的话在
`ServiceRegister` 里往 `server.Server` 注册 filter，或者加到服务的 filter 链上。
