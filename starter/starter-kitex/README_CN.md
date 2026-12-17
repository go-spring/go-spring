# starter-kitex

[English](README.md) | [中文](README_CN.md)

在 `${spring.kitex}` 下把一个 Kitex server 作为 Go-Spring starter bean 运行。
Kitex 的原生模型是每进程一个 server、在其上注册多个服务；starter 遵循这个
模型，不额外引入实例层。

Kitex 没有运行时配置文件格式——它的原生配置就是 `server.Option`——因此这个
starter 只有一个代码接缝，`Driver` bean，原生选项是它里面的普通工作：

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	s, err := StarterKitex.NewServer(c, server.WithMiddleware(myMiddleware))
	if err != nil {
		return nil, err
	}
	return s, echoservice.RegisterService(s.Server(), &EchoServiceImpl{})
}

func init() {
	gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-service
spring.kitex.driver=api
```

## 配置

starter 只绑定监听地址和身份，其余全部是原生选项。

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kitex.addr` | —（必填） | 监听地址 `host:port` |
| `spring.kitex.name` | `kitex` | 原生 basic info 中的服务名 |
| `spring.kitex.compatible-unary-middleware` | `false` | 打开 `server.WithCompatibleMiddlewareForUnary`，thrift 生成代码需要它 |
| `spring.kitex.driver` | — | 装配 server 的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——应用贡献了自己的之后就是歧义错误，需指名 |

## 装配 server

`Driver` 是唯一的代码接缝：

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

starter 无条件注册内建的 `DefaultDriver`——只带 [Config.ServerOptions] 的 `NewServer`，不注册服务——应用贡献
自己的 `Driver` bean，由 `driver` 键选中。driver 是 bean，所以服务需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `DefaultDriver{}.CreateServer`，再在 `Server.Server()` 上注册服务。服务可以一直注册到 Run 开始前。
- **替换选项列表。** 选项只在构建 server 时存在，所以需要原生 `server.Option`——TLS、注册中心、tracer、suite、
  中间件、消息大小限制——的 driver 用它们调 `NewServer(c, opts...)`（排在配置派生的选项之后），再在结果上注册
  服务。

进程之间的差异放 `Config`；不要在 driver 里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。落在
`DefaultDriver` 上的 server 不注册任何服务：可见，而非静默。

## 示例

每个示例都是独立模块，并用真实 Kitex 客户端自断言。

| 目录 | 展示内容 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 一个 server、一个生成的 Echo 服务、注入的 `Greeter`，以及客户端能读回的业务错误码 |
| [`examples/protobuf`](examples/protobuf/) | protobuf 生成的服务在一个端口上同时服务两种 protobuf 传输——KitexProtobuf 与 gRPC——客户端用 `client.WithTransportProtocol` 逐次选择 |
| [`examples/generic`](examples/generic/) | 零桩代码的泛化客户端：运行时解析 Thrift IDL，按方法名 + JSON 负载调用普通 thrift server |
| [`examples/middleware`](examples/middleware/) | 调用两侧的原生中间件：`Driver` 以原生选项提供 server 中间件和 TTHeader meta handler，客户端选项提供 client 中间件 |
| [`examples/retry`](examples/retry/) | 客户端失败重试：每次调用传 `callopt.WithRetryPolicy`，失败调用重试三次，无策略时只尝试一次 |
| [`examples/stream`](examples/stream/) | 基于 TTHeaderStreaming 的 server/client/双向 Thrift 流，两侧都带 stream 中间件 |
| [`examples/tls`](examples/tls/) | TLS 作为原生选项：server 端 `tls.NewListener` + gonet transport，客户端 TLS dialer + gonet；明文客户端被拒绝 |
| [`examples/naming-consul`](examples/naming-consul/) | Consul 服务发现：`server.WithRegistry` 注册实例，`client.WithResolver` 按名解析，停止原生 server 后注销（需要 docker） |
| [`examples/observability`](examples/observability/) | `monitor-prometheus` 统计调用并在独立端点暴露；`obs-opentelemetry` suite 把 span 导出到 Jaeger，自测会回读（需要 docker） |

## 生命周期

`addr` 无法解析或 `Driver` 返回错误都在构造期失败。`Run`
在 readiness 信号后开始服务；Kitex 在 `Run` 内绑定 listener，端口冲突在这里
暴露。`Stop` 调用原生 `Stop` 并让 `Run` 返回。

## 需要知道的边界

- **没有内置注册中心或可观测性。** starter 只构建裸的原生 server；注册、
  tracing、metrics、访问日志和治理都是应用在 `Driver` 里交给 `NewServer` 的原生
  `server.Option`。
- **服务注册归应用。** 落在内建 `DefaultDriver` 上的 server 不注册任何服务。
- **Thrift 生成代码归应用。** `kitex_gen/` 以及 `kitex`/`thriftgo` 工具链属于
  应用。
- **每进程一个 server。** Kitex 官方模型是一个 server 挂多个服务；多实例负载
  均衡需要多个进程。
- **`Stop` 一次性且必须在 `Run` 之后。** Kitex 的 `Stop` 只对已经绑定 listener
  的 server 生效，这正是 Go-Spring 的生命周期顺序。
