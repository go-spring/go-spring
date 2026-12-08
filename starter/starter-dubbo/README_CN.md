# starter-dubbo

[English](README.md) | [中文](README_CN.md)

`starter-dubbo` 把 dubbo-go server 接到 Go-Spring 的 server 生命周期上。它是 component 而不是叶子
starter：不声明 `init()`、不注册 bean、不带注册中心、consumer、指标、链路追踪、日志桥接和治理。应用用
`StarterDubbo.NewServer` 构造 server，传入导出服务的 `ServiceRegister` 和所需的 dubbo-go 原生 option，
然后自己把结果导出为 `gs.Server`。

```go
import (
	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/registry"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.dubbo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.dubbo.server.addr"))
}

// NewServer 从 ${spring.dubbo.server} 构造 server 并注册服务。
func NewServer(cfg StarterDubbo.Config) (*StarterDubbo.Server, error) {
	return StarterDubbo.NewServer(cfg, register,
		dubbo.WithRegistry(registry.WithNacos(), registry.WithAddress("127.0.0.1:8848")),
	)
}

// register 拥有应用自己的服务。
func register(svr *server.Server) error {
	return greet.RegisterGreetServiceHandler(svr, &GreetProvider{})
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.dubbo.server.addr` | —（必填） | 监听地址 `host:port`；不配置则 server 不启动 |
| `spring.dubbo.server.name` | `go-spring` | dubbo 应用名 |
| `spring.dubbo.server.protocol` | `tri` | dubbo 协议：`tri`、`dubbo`、`jsonrpc` 或 `rest` |

## 生命周期

`NewServer` 构造 dubbo-go instance（协议绑定到 `addr`）、创建 server 并在构造期执行 `ServiceRegister`，
所以地址非法或注册失败都会让启动失败。`Run` 在收到就绪信号后开始服务；`Stop` 让 `Run` 返回，
Go-Spring 据此完成关闭流程。

## 哪些东西归应用

注册中心、配置中心、元数据上报、指标、链路追踪、优雅关闭参数、filter、dubbo-go 日志和治理（限流、
放火）都不内置。需要的话作为 `dubbo.InstanceOption` 传给 `NewServer`，或者在 `ServiceRegister` 里自己加。
