# starter-grpc/server

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 gRPC server：每个配置条目一个 server。starter 决定有哪些 server、监听在哪里、
连接怎么超时、消息多大、keepalive 怎么配；应用的 `Server` bean 负责装配每个 server，并注册自己的服务。
设计说明见包文档（`go doc go-spring.org/starter-grpc/server`）。

## 快速开始

```go
type apiServer struct{ svc *EchoService }

func (s *apiServer) Build(ctx context.Context, name string, config StarterGRPCServer.Config, runtime *inbound.Runtime) (*StarterGRPCServer.Instance, error) {
	instance, err := StarterGRPCServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	proto.RegisterEchoServiceServer(instance.GRPC, s.svc)
	return instance, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterGRPCServer.Server { return &apiServer{svc} }).Name("api")
}
```

```properties
spring.grpc.api.addr=:9494
```

## 配置

### `spring.grpc.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.grpc.<name>.addr` | — (必填) | 监听地址；不配置就没有这个 server |
| `spring.grpc.<name>.connection-timeout` | `0` | 连接超时（`0` 保持 gRPC 默认） 负值在绑定期报错。 |
| `spring.grpc.<name>.max-recv-msg-size` | `0` | 入站消息大小上限，单位字节（`0` 保持 gRPC 默认） 负值在绑定期报错。 |
| `spring.grpc.<name>.max-send-msg-size` | `0` | 出站消息大小上限，单位字节（`0` 保持 gRPC 默认） 负值在绑定期报错。 |
| `spring.grpc.<name>.max-concurrent-streams` | `0` | 每连接最大并发流（`0` 保持 gRPC 默认） |
| `spring.grpc.<name>.keepalive.time` | `0` | keepalive ping 间隔 负值在绑定期报错。 |
| `spring.grpc.<name>.keepalive.timeout` | `0` | keepalive ping 超时 负值在绑定期报错。 |
| `spring.grpc.<name>.keepalive.max-connection-idle` | `0` | 连接空闲多久后关闭 负值在绑定期报错。 |
| `spring.grpc.<name>.keepalive.max-connection-age` | `0` | 连接最大存活时间 负值在绑定期报错。 |
| `spring.grpc.<name>.tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `spring.grpc.<name>.tls.cert-file` | | 服务端证书 |
| `spring.grpc.<name>.tls.key-file` | | 服务端私钥 |
| `spring.grpc.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

`Server` bean 名为 `<name>`，starter 导出的 `gs.Server` 名为 `grpc.<name>`。

starter 构造的是裸的 `grpc.NewServer`：不注册服务、不装拦截器。server 上提供的一切都由应用给出。

## 装配 server

`Server` 是唯一的代码接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server；starter 再把它包成条目的
`ServerStarter`，由它负责生命周期。每个条目 `spring.grpc.<name>` 必须有且只有一个 `Server` bean，
名字就是 `<name>`；没有就构造失败。没有选择键。内建的 `NewInstance`——应用了 `Config.ServerOptions`
（大小、超时、keepalive、TLS）的 `*grpc.Server` 的标准装配——不注册成 bean，应用的 `Server` bean 在
`Build` 里调它，再在 `Instance.GRPC` 上注册服务。`Server` 是 bean，所以服务需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在 `Instance.GRPC` 上注册服务，它与原生 gRPC server 暴露的
  是同一个 `grpc.ServiceRegistrar`。服务可以一直注册到 `Serve` 开始之前，所以注册服务用这个形态就够了。
  快速开始就是这个形态。
- **替换。** 选项只在构建 `*grpc.Server` 时存在，所以要加拦截器或其他 `grpc.ServerOption` 的 `Server`
  bean 调 `Config.ServerOptions`，追加自己的，构建 `*grpc.Server`，直接返回自己的 `Instance`：

```go
func (s *apiServer) Build(ctx context.Context, name string, config StarterGRPCServer.Config, runtime *inbound.Runtime) (*StarterGRPCServer.Instance, error) {
	opts, err := config.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, grpc.ChainUnaryInterceptor(loggingInterceptor))
	instance := &StarterGRPCServer.Instance{Addr: config.Addr, GRPC: grpc.NewServer(opts...)}
	proto.RegisterEchoServiceServer(instance.GRPC, s.svc)
	return instance, nil
}
```

server 之间的差异放 `Config`；服务不同的 server 就是另一个 `Server` bean。不要在 `Server` bean 里按
`name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic/`](examples/basic/) | 一个 server、一个 `Server` bean：应用的 `EchoService` 与标准的 `grpc_health_v1` 服务注册在 `Instance.GRPC` 上，条目里配了消息大小上限和 keepalive |

## 生命周期

TLS 配置错误、`Server` 返回错误，都在构造期失败。`Run` 立即绑定监听器——端口冲突在启动期失败——
并在就绪信号之后开始服务。`Stop` 通过 `grpc.Server.GracefulStop` 排空在途 RPC，所以 server 停止时
监听端口随之释放。

## 需要知道的边界

- **不内建任何策略。** 恢复、追踪、指标、拦截器、访问日志、参数校验、`grpc_health_v1` 服务与治理都属于
  应用的 `Server`，由它来决定；`grpc.NewServer` 只拿到 `Config.ServerOptions`，应用不加的话就既不注册
  服务也不装拦截器。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
- **`ca-file` 即 mTLS。** 设置后要求并校验客户端证书；普通 TLS 留空即可。
- **选项是 server 级的。** 它们是标准装配构建的那个 `*grpc.Server` 的属性；替换了装配的 server 自己拥有它们。
