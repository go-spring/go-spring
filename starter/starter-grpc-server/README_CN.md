# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` 把每个 `${spring.grpc.<name>}` 条目变成一个 gRPC server bean，并导出为 `gs.Server`。
starter 不注册任何服务、不装任何拦截器或中间件：整个装配归 `Driver`。内置的 `DefaultDriver` 是标准装配
（按条目配置构建的裸 `grpc.Server`）；应用需要注册服务或加原生 option 时，提供自己的 `Driver` bean。

```go
import StarterGRPCServer "starter-grpc-server"

type apiDriver struct{}

func (apiDriver) CreateServer(_ context.Context, _ string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	svr := grpc.NewServer(append(opts, grpc.ChainUnaryInterceptor(loggingInterceptor))...)
	proto.RegisterEchoServiceServer(svr, &EchoService{})
	return StarterGRPCServer.NewServer(c.Addr, svr), nil
}

func init() {
	gs.Provide(func() StarterGRPCServer.Driver { return apiDriver{} }).Name("grpcApiDriver")
}
```

```properties
spring.grpc.api.addr=:9494
spring.grpc.api.driver=grpcApiDriver
```

## 配置

按实例，前缀 `spring.grpc.<name>`：

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.grpc.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.grpc.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.grpc.<name>.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.grpc.<name>.connection-timeout` | `0` | 连接超时（`0` 保持 gRPC 默认） |
| `spring.grpc.<name>.max-recv-msg-size` | `0` | 入站消息大小上限（字节，`0` 保持 gRPC 默认） |
| `spring.grpc.<name>.max-send-msg-size` | `0` | 出站消息大小上限（字节，`0` 保持 gRPC 默认） |
| `spring.grpc.<name>.max-concurrent-streams` | `0` | 每连接最大并发流（`0` 保持 gRPC 默认） |
| `spring.grpc.<name>.keepalive.time` | `0` | keepalive ping 间隔 |
| `spring.grpc.<name>.keepalive.timeout` | `0` | keepalive ping 超时 |
| `spring.grpc.<name>.keepalive.max-connection-idle` | `0` | 连接空闲多久后关闭 |
| `spring.grpc.<name>.keepalive.max-connection-age` | `0` | 连接最大存活时间 |
| `spring.grpc.<name>.tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `spring.grpc.<name>.tls.cert-file` | | 服务端证书 |
| `spring.grpc.<name>.tls.key-file` | | 服务端私钥 |
| `spring.grpc.<name>.tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再在 `Server.GRPC()` 上注册服务、安装拦截器。
- **替换**：调用 `Config.ServerOptions` 取传输层 option，追加自己的，构建 `grpc.Server` 后通过 `StarterGRPCServer.NewServer(addr, server)` 返回。

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再在 `Server.GRPC()` 上注册服务、安装拦截器。
- **替换**：调用 `Config.ServerOptions` 取传输层 option，追加自己的，构建 `grpc.Server` 后通过 `StarterGRPCServer.NewServer(addr, server)` 返回。

## 生命周期

TLS 配置错误在构造期失败。`Run` 立即绑定监听器（端口冲突在启动期就失败），收到就绪信号后开始服务；`Stop` 用 `grpc.Server.GracefulStop` 排空在途 RPC。

## 哪些东西归应用

恢复、链路追踪、指标、访问日志、`grpc_health_v1` 服务、参数校验、治理（限流、放火）和压测标识都不内置。需要的话在自己的 Driver 里加。
