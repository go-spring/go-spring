# starter-kitex

[English](README.md) | [中文](README_CN.md)

`starter-kitex` 把 [Kitex](https://github.com/cloudwego/kitex) server 接到 Go-Spring 的 server 生命周期上。
它是 component 而不是叶子 starter：不声明 `init()`、不注册 bean、不带任何中间件。应用用
`StarterKitex.NewServer` 构造 server，传入绑定服务的 `ServiceRegister` 和需要的原生 `server.Option`，
然后自己把结果导出为 `gs.Server`。

```go
import StarterKitex "go-spring.org/starter-kitex"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kitex.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kitex.server.addr"))
}

// NewServer 从 ${spring.kitex.server} 构造 server 并绑定应用的服务。
func NewServer(cfg StarterKitex.Config) (*StarterKitex.Server, error) {
	return StarterKitex.NewServer(cfg, register)
}

// register 拥有服务表：把每个生成的 RegisterService 包在这里。
func register(svr server.Server) error {
	return echoservice.RegisterService(svr, &EchoServiceImpl{})
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kitex.server.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.kitex.server.name` | `kitex` | 写进 server basic info 的服务名 |
| `spring.kitex.server.compatible-unary-middleware` | `false` | 打开 `server.WithCompatibleMiddlewareForUnary`，thrift 生成的服务需要 |

## 生命周期

`NewServer` 在构造期解析 `addr`、构造原生 `server.Server` 并应用 `ServiceRegister`，所以地址错误或注册失败
都会让启动失败。`Run` 收到就绪信号后开始服务（Kitex 在 `Run` 内部绑定监听器，端口冲突在这里暴露）；
`Stop` 调用原生 `Stop` 并让 `Run` 返回。

## 哪些东西归应用

中间件、服务注册（`server.WithRegistry`）、链路追踪、指标、访问日志、治理都不内置。把原生
`server.Option` 传给 `NewServer`，或者在 `ServiceRegister` 里自己加。
