# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` 把 gRPC server 接到 Go-Spring 的 server 生命周期上。它是 component 而不是
叶子 starter：不声明 `init()`、不注册 bean、不带任何拦截器。应用用 `StarterGRPCServer.NewServer`
构造 server，传入注册服务的 `ServiceRegister`（以及自己需要的 `grpc.ServerOption`），然后自己把
结果导出为 `gs.Server`。

```go
import StarterGRPCServer "go-spring.org/starter-grpc-server"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.grpc.server.addr"))
}

// NewServer 从 ${spring.grpc.server} 构造 server 并注册服务。
func NewServer(cfg StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	return StarterGRPCServer.NewServer(cfg, registerServices)
}

// registerServices 拥有整个 server：健康服务、应用拦截器、业务服务。
func registerServices(svr *grpc.Server) {
	proto.RegisterEchoServiceServer(svr, &EchoService{})
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.grpc.server.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.grpc.server.connection-timeout` | `0` | 连接超时（`0` 保持 gRPC 默认） |
| `spring.grpc.server.max-recv-msg-size` | `0` | 入站消息大小上限（字节，`0` 保持 gRPC 默认） |
| `spring.grpc.server.max-send-msg-size` | `0` | 出站消息大小上限（字节，`0` 保持 gRPC 默认） |
| `spring.grpc.server.max-concurrent-streams` | `0` | 每连接最大并发流（`0` 保持 gRPC 默认） |
| `spring.grpc.server.keepalive.time` | `0` | keepalive ping 间隔 |
| `spring.grpc.server.keepalive.timeout` | `0` | keepalive ping 超时 |
| `spring.grpc.server.keepalive.max-connection-idle` | `0` | 连接空闲多久后关闭 |
| `spring.grpc.server.keepalive.max-connection-age` | `0` | 连接最大存活时间 |
| `spring.grpc.server.tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `spring.grpc.server.tls.cert-file` | | 服务端证书 |
| `spring.grpc.server.tls.key-file` | | 服务端私钥 |
| `spring.grpc.server.tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

## 生命周期

`NewServer` 在构造期就建好 `grpc.Server` 并执行注册函数，所以 TLS 配置错误在构造期就失败。`Run`
立即绑定监听器（端口冲突在启动期就失败），收到就绪信号后开始服务； `Stop` 通过
`grpc.Server.GracefulStop` 排空在途 RPC。

## 哪些东西归应用

恢复、链路追踪、指标、访问日志、`grpc_health_v1` 健康服务、参数校验、治理（限流、放火）和压测
流量识别都不内置。需要的话在 `ServiceRegister` 里自己加，或者通过传给 `NewServer` 的
`grpc.ServerOption` 加。
