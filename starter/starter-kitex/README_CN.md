# starter-kitex

[English](README.md) | [中文](README_CN.md)

在 `${spring.kitex}` 下把一个 Kitex server 作为 Go-Spring starter bean 运行。
Kitex 的原生模型是每进程一个 server、在其上注册多个服务；starter 遵循这个
模型，不额外引入实例层。

Kitex 没有运行时配置文件格式——它的原生配置就是 `server.Option`——因此这个
starter 只有一个代码 seam 和一个原生选项入口：

- `RegisterFunc`（必填）在原生 server 上注册应用的服务，并接收配置的服务名。
  配置了 server 却没有它时，启动失败，而不是静默地什么都不服务。
- `OptionsFunc`（可选）返回原生 `server.Option`：TLS、注册中心、tracer、suite、
  中间件和消息大小限制。starter 通过 `gs.OnMissingBean` 提供空默认值，不需要
  的应用什么都不用写。

```go
func init() {
	gs.Provide(func() StarterKitex.RegisterFunc {
		return func(name string, s server.Server) error {
			return echoservice.RegisterService(s, &EchoServiceImpl{})
		}
	}).Caller(1)

	gs.Provide(func() StarterKitex.OptionsFunc {
		return func(StarterKitex.Config) ([]server.Option, error) {
			return []server.Option{server.WithMiddleware(myMiddleware)}, nil
		}
	}).Caller(1)
}
```

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-service
```

## 配置

starter 只绑定监听地址和身份，其余全部是原生选项。

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kitex.addr` | —（必填） | 监听地址 `host:port` |
| `spring.kitex.name` | `kitex` | 原生 basic info 中的服务名，并传给 `RegisterFunc` |
| `spring.kitex.compatible-unary-middleware` | `false` | 打开 `server.WithCompatibleMiddlewareForUnary`，thrift 生成代码需要它 |
| `spring.kitex.register-func` | — | `RegisterFunc` bean 名；为空表示容器中唯一的那个 |

## 示例

每个示例都是独立模块，并用真实 Kitex 客户端自断言。

| 目录 | 展示内容 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 一个 server、一个生成的 Echo 服务、注入的 `Greeter`，以及客户端能读回的业务错误码 |
| [`examples/middleware`](examples/middleware/) | 调用两侧的原生中间件：`OptionsFunc` 提供 server 中间件和 TTHeader meta handler，客户端选项提供 client 中间件 |
| [`examples/retry`](examples/retry/) | 客户端失败重试：每次调用传 `callopt.WithRetryPolicy`，失败调用重试三次，无策略时只尝试一次 |
| [`examples/stream`](examples/stream/) | 基于 TTHeaderStreaming 的 server/client/双向 Thrift 流，两侧都带 stream 中间件 |
| [`examples/tls`](examples/tls/) | TLS 作为原生选项：server 端 `tls.NewListener` + gonet transport，客户端 TLS dialer + gonet；明文客户端被拒绝 |
| [`examples/naming-consul`](examples/naming-consul/) | Consul 服务发现：`server.WithRegistry` 注册实例，`client.WithResolver` 按名解析，停止原生 server 后注销（需要 docker） |
| [`examples/observability`](examples/observability/) | `monitor-prometheus` 统计调用并在独立端点暴露；`obs-opentelemetry` suite 把 span 导出到 Jaeger，自测会回读（需要 docker） |

## 生命周期

`addr` 无法解析、`OptionsFunc` 报错或 `RegisterFunc` 报错都在构造期失败。`Run`
在 readiness 信号后开始服务；Kitex 在 `Run` 内绑定 listener，端口冲突在这里
暴露。`Stop` 调用原生 `Stop` 并让 `Run` 返回。

## 需要知道的边界

- **没有内置注册中心或可观测性。** starter 只构建裸的原生 server；注册、
  tracing、metrics、访问日志和治理都是应用从 `OptionsFunc` 返回的原生
  `server.Option`。
- **服务注册归应用。** 没有 `RegisterFunc` 时 starter 不创建 server bean；
  配置了 server 却没有它会校验失败。
- **Thrift 生成代码归应用。** `kitex_gen/` 以及 `kitex`/`thriftgo` 工具链属于
  应用。
- **每进程一个 server。** Kitex 官方模型是一个 server 挂多个服务；多实例负载
  均衡需要多个进程。
- **`Stop` 一次性且必须在 `Run` 之后。** Kitex 的 `Stop` 只对已经绑定 listener
  的 server 生效，这正是 Go-Spring 的生命周期顺序。
