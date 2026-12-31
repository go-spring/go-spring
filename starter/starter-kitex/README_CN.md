# starter-kitex

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行一个 Kitex server。Kitex 的原生模型是每进程一个 server、在其上注册多个服务，
starter 遵循这个模型：starter 决定 server 监听在哪里、叫什么名字；应用的 `Server` bean 负责装配这个
server，给出它的原生 option，并在它上面注册服务。设计说明见包文档（`go doc go-spring.org/starter-kitex`）。

## 快速开始

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}
```

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-service
```

## 配置

### `spring.kitex` —— 这个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kitex.addr` | — (必填) | 监听地址 `host:port`；不配置就没有这个 server |
| `spring.kitex.name` | `kitex` | 原生 basic info 中的服务名 |
| `spring.kitex.compatible-unary-middleware` | `false` | 打开 `server.WithCompatibleMiddlewareForUnary`，thrift 生成代码需要它 |
| `spring.kitex.tls.enabled` | `false` | 以 TLS 服务：在构造期于 `addr` 上绑定 listener，包成 TLS listener 交给 kitex；transport 切到 gonet，也就是能从 `tls.Listener` accept 的那个 |
| `spring.kitex.tls.cert-file` / `spring.kitex.tls.key-file` | —（`tls.enabled` 时必填） | server 密钥对，PEM；没有它握手无法完成 |
| `spring.kitex.tls.ca-file` | （空） | 信任签发客户端证书的 CA 包；设了就要求并校验客户端证书（双向 TLS） |
| `spring.kitex.tls.server-name`、`spring.kitex.tls.insecure-skip-verify` | （空）/ `false` | 共享块的客户端侧旋钮，对 server 无效 |

server bean 名为 `kitex`。

Kitex 没有运行时配置文件格式，starter 也不把它的原生 `server.Option` 镜像成任何配置键，只有上面这几项
除外。其余一切，都是应用在自己的 `Server` bean 里交给 `NewInstance` 的原生 option。

## 装配 server

`Server` 是唯一的代码接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它被调用一次，拿到家族名和 `Config`，返回可直接服务的 server；starter 再把它包成 `ServerStarter`，由它
负责生命周期。整个进程必须有且只有一个 `Server` bean，名字就是 `kitex`；没有的话进程校验失败。没有
选择键。内建的 `NewInstance`——只带 `Config.ServerOptions`、不注册服务的标准装配——不注册成 bean，
应用的 `Server` bean 在 `Build` 里调它，再在 `Instance.Server` 上注册服务。`Server` 是 bean，
所以服务需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance(config)`，然后在 `Instance.Server` 上注册服务。一个进程要提供多个
  Kitex 服务的话，就在这同一个 bean 里把它们都注册上。快速开始就是这个形态。
- **替换选项列表。** 选项只在构建 server 时存在，所以需要原生 `server.Option`——注册中心、tracer、
  suite、中间件、消息大小限制——的 `Server` bean 用它们调 `NewInstance(config, opts...)`（排在配置
  派生的选项之后），再在结果上注册服务。TLS 是一个配置键：`NewInstance` 把 `tls` 块经
  `server.WithListener` 变成 `tls.Listener`，并切到 gonet transport，因为默认的 netpoll transport 直接读
  socket 的 fd，看不到 TLS 层。在这之后自己设置 transport factory 的 `Server` bean 要自己做这个切换。
  bean 仍可以按原生方式包自己的 listener（[examples/tls](examples/tls/)）；块关闭时一切不变。

进程之间的差异放 `Config`。不要在 `Server` bean 里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 示例

每个示例都是独立模块，并用真实 Kitex 客户端自断言。

| 目录 | 展示内容 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 一个 server 和一个生成的 Echo 服务：`Server` bean 拿到配置生成的 option，一个不加，注册服务 |
| [`examples/protobuf`](examples/protobuf/) | protobuf 生成的服务在一个端口上同时服务两种 protobuf 传输——KitexProtobuf 与 gRPC——客户端用 `client.WithTransportProtocol` 逐次选择 |
| [`examples/generic`](examples/generic/) | 零桩代码的泛化客户端：运行时解析 Thrift IDL，按方法名 + JSON 负载调用普通 thrift server |
| [`examples/middleware`](examples/middleware/) | 调用两侧的原生中间件：`Server` bean 里的三个 server 中间件分别展示嵌套顺序、经 context 给 handler 传值、不经 handler 直接应答；外加一个 client 中间件 |
| [`examples/retry`](examples/retry/) | 客户端失败重试：每次调用传 `callopt.WithRetryPolicy`，失败调用重试三次，无策略时只尝试一次 |
| [`examples/stream`](examples/stream/) | 基于 TTHeaderStreaming 的 server/client/双向 Thrift 流，两侧都带 stream 中间件 |
| [`examples/tls`](examples/tls/) | TLS 作为原生选项：server 端 `tls.NewListener` + gonet transport，客户端 TLS dialer + gonet；明文客户端被拒绝 |
| [`examples/naming-consul`](examples/naming-consul/) | Consul 服务发现：`server.WithRegistry` 注册实例，`client.WithResolver` 按名解析，停止原生 server 后注销（需要 docker） |
| [`examples/observability`](examples/observability/) | `monitor-prometheus` 统计调用并在独立端点暴露；`obs-opentelemetry` suite 把 span 导出到 Jaeger，自测会回读（需要 docker） |

## 生命周期

`addr` 无法解析或 `Server` 返回错误都在构造期失败。`Run` 在 readiness 信号后开始服务；Kitex 在 `Run` 内
绑定 listener，端口冲突在这里暴露——除非打开了 `tls.enabled`，这时 listener 在构造期绑定，
`Instance.Addr` 就是绑定后的地址。`Stop` 调用原生 `Stop` 并让 `Run` 返回。

## 需要知道的边界

- **没有内置注册中心或可观测性。** starter 只构建裸的原生 server；注册、tracing、metrics、访问日志和
  治理都是应用在 `Server` bean 里交给 `NewInstance` 的原生 `server.Option`。
- **服务注册归应用。** 标准装配不注册任何服务；server 提供什么，取决于 `Server` bean 在
  `Instance.Server` 上注册了什么。
- **Thrift 生成代码归应用。** `kitex_gen/` 以及 `kitex`/`thriftgo` 工具链属于应用。
- **每进程一个 server。** Kitex 官方模型是一个 server 挂多个服务；多实例负载均衡需要多个进程。
- **`Stop` 一次性且必须在 `Run` 之后。** Kitex 的 `Stop` 只对已经绑定 listener 的 server 生效，这正是
  Go-Spring 的生命周期顺序。
