# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` 把每个 `${spring.grpc.<name>}` 条目变成一个导出的 `gs.Server` 的 gRPC server
bean。starter 拥有 server 生命周期(监听、大小、keepalive、TLS)并构建 `*grpc.Server`;应用提供一个
`RegisterFunc` bean 注册服务,以及一个可选的 `OptionsFunc` bean 提供只能在构造期存在的选项
(拦截器等)。

```go
import StarterGRPCServer "go-spring.org/starter-grpc-server"

func init() {
	gs.Provide(func(svc *EchoService) StarterGRPCServer.RegisterFunc {
		return func(name string, s *StarterGRPCServer.Server) error {
			proto.RegisterEchoServiceServer(s.GRPC(), svc)
			return nil
		}
	})
}
```

```properties
spring.grpc.api.addr=:9494
```

一个 `RegisterFunc` bean 可服务所有实例;各实例行为不同时按传入的 `name` 派发。没有 `RegisterFunc`
bean 就不会创建 server。

## 配置

每个实例,位于 `spring.grpc.<name>` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例注册服务的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址;不配置就没有实例 |
| `connection-timeout` | `0` | 连接超时(`0` 保持 gRPC 默认) |
| `max-recv-msg-size` | `0` | 入站消息大小上限(字节,`0` 保持 gRPC 默认) |
| `max-send-msg-size` | `0` | 出站消息大小上限(字节,`0` 保持 gRPC 默认) |
| `max-concurrent-streams` | `0` | 每连接最大并发流(`0` 保持 gRPC 默认) |
| `keepalive.time` | `0` | keepalive ping 间隔 |
| `keepalive.timeout` | `0` | keepalive ping 超时 |
| `keepalive.max-connection-idle` | `0` | 连接空闲多久后关闭 |
| `keepalive.max-connection-age` | `0` | 连接最大存活时间 |
| `tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `tls.cert-file` | | 服务端证书 |
| `tls.key-file` | | 服务端私钥 |
| `tls.ca-file` | | 信任的客户端 CA;设置后要求客户端证书(mTLS) |

## 注册服务

`RegisterFunc` 拿到活的 `*Server`,在 `Server.GRPC()` 上注册服务。`Config` 派生的传输层选项
(大小、keepalive、TLS)已应用到那个 `*grpc.Server` 上,由 starter 拥有。

### 构造期选项

拦截器以及其他必须在 server 构建时生效的 `grpc.ServerOption` 归 `OptionsFunc`,不属于
`RegisterFunc`。starter 注册一个空操作的默认实现;同类型的应用 bean 会替换它(`OnMissingBean`)。
返回的选项追加在 `Config` 派生的选项之后:

```go
gs.Provide(func() StarterGRPCServer.OptionsFunc {
	return func(c StarterGRPCServer.Config) ([]grpc.ServerOption, error) {
		return []grpc.ServerOption{grpc.ChainUnaryInterceptor(loggingInterceptor)}, nil
	}
})
```

`OptionsFunc` 返回错误会中断构造。

## 生命周期

TLS 配置错误在构造期失败。`Run` 立即绑定监听器(端口冲突在启动期失败),在就绪信号之后才 serve;
`Stop` 用 `grpc.Server.GracefulStop` 排空在途 RPC。

## 归应用负责的部分

恢复、链路追踪、指标、访问日志、`grpc_health_v1` 服务、参数校验、治理(限流、放火)和压测标识
都不内建。服务在 `RegisterFunc` 里注册;拦截器等构造期选项在 `OptionsFunc` 里安装。
