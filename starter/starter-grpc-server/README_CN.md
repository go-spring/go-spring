# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` 把每个 `${spring.grpc.<name>}` 条目变成一个导出的 `gs.Server` 的 gRPC server
bean。starter 拥有 server 生命周期(监听、优雅停机)并导出 `*grpc.Server` 的标准装配(大小、keepalive、
TLS);应用的 `Driver` bean 负责装配每个 server 并注册自己的服务。

```go
import StarterGRPCServer "go-spring.org/starter-grpc-server"

type apiDriver struct{ svc *EchoService }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	s, err := StarterGRPCServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	proto.RegisterEchoServiceServer(s.GRPC(), d.svc)
	return s, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterGRPCServer.Driver { return &apiDriver{svc} }).Name("api")
}
```

```properties
spring.grpc.api.addr=:9494
spring.grpc.api.driver=api
```

## 配置

族级,`spring.grpc` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `default-driver` | — | 没写自己 `driver` 的条目都用的 `Driver` bean。在基线里写一次,不用逐条目写 |

逐实例,`spring.grpc.<name>` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `driver` | `spring.grpc.default-driver` | 装配本实例的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——在内建 `DefaultDriver` 是唯一一个时成立;出现多个时空键是歧义错误,需指名 |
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

## 装配 server

`Driver` 是唯一的代码接缝:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

它每个条目被调用一次,拿到条目名和 `Config`,返回可直接服务的 server。starter 无条件注册内建的
`DefaultDriver`——应用了 [Config.ServerOptions] 的裸 `*grpc.Server`——它不注册任何服务。应用贡献自己的
`Driver` bean,由条目的 `driver` 键选中。driver 是 bean,所以服务需要什么它就能注入什么。

两种定制形态:

- **在默认之上加。** 调 `DefaultDriver{}.CreateServer`,然后在 `Server.GRPC()` 上注册服务。服务可以一直
  注册到 Serve 开始之前,所以注册服务用这个形态就够。
- **替换。** 选项只在构建 `*grpc.Server` 时存在,所以要加拦截器或其他 `grpc.ServerOption` 的 driver 调
  `Config.ServerOptions`,追加自己的,构建 `*grpc.Server`,再用 `NewServer` 包起来:

```go
func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, grpc.ChainUnaryInterceptor(loggingInterceptor))
	s := StarterGRPCServer.NewServer(name, c.Addr, grpc.NewServer(opts...))
	proto.RegisterEchoServiceServer(s.GRPC(), d.svc)
	return s, nil
}
```

server 之间的差异放 `Config`;服务不同的 server 就是另一个 `Driver` bean。不要在 driver 里按 `name`
分支——`scripts/check-driver-name.sh` 会拒绝。解析到 `DefaultDriver` 的条目起得来但没有注册任何服务:
可见而非静默;一个 `driver` 为空又没有自己的 driver 的条目得到的就是它。

## 生命周期

TLS 配置错误在构造期失败。`Run` 立即绑定监听器(端口冲突在启动期失败),在就绪信号之后才 serve;
`Stop` 用 `grpc.Server.GracefulStop` 排空在途 RPC。

## 归应用负责的部分

恢复、链路追踪、指标、访问日志、`grpc_health_v1` 服务、参数校验、治理(限流、放火)和压测标识
都不内建。服务在 `Driver` 里注册;拦截器等构造期选项也在 `Driver` 里,走替换形态。
