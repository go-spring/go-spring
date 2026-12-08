# starter-go-zero

[English](README.md) | [中文](README_CN.md)

`starter-go-zero` 把 [go-zero](https://github.com/zeromicro/go-zero) server 接到 Go-Spring 的 server 生命周期上。
它是 component 而不是叶子 starter：不声明 `init()`、不注册 bean、不装中间件和日志桥。应用用各包的 `NewServer`
构造 server，传入挂载路由或服务的注册回调以及需要的原生 `RestConf` / `RpcServerConf` 调优，然后自己把结果
导出为 `gs.Server`。

一个模块两个包：

- `rest`（`StarterGoZeroREST`）：`rest.Server`，HTTP 与 WebSocket
- `zrpc`（`StarterGoZeroZRPC`）：`zrpc.RpcServer`，gRPC

```go
import (
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
)

func init() {
	gs.Provide(NewRestServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.rest.server.addr"))

	gs.Provide(NewZrpcServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.zrpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.zrpc.server.addr"))
}

// NewRestServer 从 ${spring.go-zero.rest.server} 构造 HTTP server 并挂载路由；
// configure 函数调优原生 RestConf。
func NewRestServer(cfg StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	return StarterGoZeroREST.NewServer(cfg, handlers, func(c *rest.RestConf) {
		c.Timeout = 3000
	})
}

// NewZrpcServer 从 ${spring.go-zero.zrpc.server} 构造 gRPC server 并注册服务；
// configure 函数调优原生 RpcServerConf。
func NewZrpcServer(cfg StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	return StarterGoZeroZRPC.NewServer(cfg, func(s *grpc.Server) { ... })
}
```

## 配置

### rest（`${spring.go-zero.rest.server}`）

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero.rest.server.addr` | —（必填） | 监听 `host:port`；host 为空表示监听所有网卡；不配置则 server 不启动 |
| `spring.go-zero.rest.server.name` | `go-zero` | 服务名 |

### zrpc（`${spring.go-zero.zrpc.server}`）

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero.zrpc.server.addr` | —（必填） | 监听 `host:port`；不配置则 server 不启动 |
| `spring.go-zero.zrpc.server.name` | `go-zero` | 服务名 |

go-zero `RestConf` / `RpcServerConf` 上的其余字段（超时、CORS、中间件、etcd 发布、鉴权、TLS、遥测、
DevServer）这里都不绑定：通过 `configure` 函数自己设。

## 生命周期

`NewServer` 在构造期构造原生 server 并应用注册回调，所以地址错误或注册失败都会让启动失败。`Run` 收到就绪信号后
开始服务；go-zero 在 `Start` 内部绑定监听器，绑定失败会 panic，这是它的原生行为。go-zero 没有按 server 的
stop，所以 `Stop` 执行 go-zero 的进程级 shutdown 阶段（`proc.Shutdown`，也就是它自己的信号处理跑的那组
listener）：进程内每个 go-zero server 都关闭监听器并排空，`Run` 随之返回。

## 哪些东西归应用

链路追踪、指标、logx writer、访问日志、恢复、熔断、限流、etcd 注册、治理都不内置。需要的话通过 `configure`
设到原生 conf 上，或者在注册回调里自己挂。
