# starter-goframe

[English](README.md) | [中文](README_CN.md)

`starter-goframe` 把 [gogf/gf](https://github.com/gogf/gf)（goframe）的 server 接到 Go-Spring 的 server 生命周期上。
它是 component 而不是叶子 starter：不声明 `init()`、不注册 bean、不带中间件，也不装日志桥和服务注册。
应用用子包的 `NewServer` 构造 server，传入绑定自己 handler 的 `ServiceRegister`，然后自己把结果导出为 `gs.Server`。

goframe 有多种传输，所以本模块拆成 **四个独立的子包**，只 import 需要的那个：

| 子包 | goframe server | 配置前缀 | 注册钩子 |
| --- | --- | --- | --- |
| `go-spring.org/starter-goframe/http` | `*ghttp.Server` | `spring.goframe.http.server` | `ServiceRegister func(*ghttp.RouterGroup)` |
| `go-spring.org/starter-goframe/grpc` | `grpcx.GrpcServer` | `spring.goframe.grpc.server` | `ServiceRegister func(grpc.ServiceRegistrar)` |
| `go-spring.org/starter-goframe/tcp` | `*gtcp.Server` | `spring.goframe.tcp.server` | `ServiceRegister func(*gtcp.Server)` |
| `go-spring.org/starter-goframe/ws` | `*ghttp.Server`（WebSocket 升级） | `spring.goframe.ws.server` | `ServiceRegister func(*ghttp.Server)` |

```go
import StarterGoFrameHTTP "go-spring.org/starter-goframe/http"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.http.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.http.server.addr"))
}

// NewServer 从 ${spring.goframe.http.server} 构造 server 并绑定路由。
func NewServer(cfg StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	return StarterGoFrameHTTP.NewServer(cfg, register)
}

// register 在 goframe 的响应包装路由组里绑定路由。
func register(group *ghttp.RouterGroup) {
	group.ALL("/hello", func(r *ghttp.Request) { r.Response.Writeln("Hello World!") })
}
```

其余三个子包形状相同，见各自的 `example/` 目录。

## 配置

只有 `addr` 必填；配了它 server bean 才存在。没有 `enabled` 开关。

### `spring.goframe.http.server`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | server 名 |

### `spring.goframe.grpc.server`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | 服务名 |

### `spring.goframe.tcp.server`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | server 名 |

### `spring.goframe.ws.server`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | server 名 |

## 生命周期

`http`/`ws`/`grpc` 在就绪信号后调用 goframe 非阻塞的 `Start()`，`Stop` 时 `Shutdown()`/`Stop()`；
`tcp` 把 goframe 阻塞的 `Run()` 放在 goroutine 里，`Stop` 时关闭监听器。

## 哪些东西归应用

恢复、链路追踪、指标、CORS、鉴权、健康路由、治理、glog 桥接以及 gsvc/etcd 注册都不内置。
中间件在 `ServiceRegister` 里自己加；需要服务发现时在 `NewServer` 之前原生调用 `gsvc.SetRegistry`
（ghttp/grpcx 在构造时快照它）。
