# starter-kitex

[English](README.md) | [中文](README_CN.md)

`starter-kitex` 在 `${spring.kitex}` 下运行一个 Kitex server，并导出为 `gs.Server`。
Kitex 每个进程只有一个 server，因此没有实例层级：一个进程的多个服务都注册在这一个 server 上。

starter 不注册任何服务、不装任何拦截器或中间件。这些归两个 bean：

- `RegisterFunc`（必需）把应用的服务注册到原生 server 上。它也是创建 server bean 的开关：
  没有它就没有可服务的对象，starter 不会注册 `gs.Server`。
- `OptionsFunc`（可选）返回原生 `server.Option`，追加在配置生成的 option 之后。TLS、注册中心、
  tracer、suite 与中间件都放这里。starter 通过 `gs.OnMissingBean` 提供一个 no-op 默认 bean：
  不需要的应用什么都不用写，需要应用自己的 bean 会替换默认实现。

```go
import StarterKitex "go-spring.org/starter-kitex"

func init() {
	gs.Provide(func() StarterKitex.RegisterFunc {
		return func(s server.Server) error {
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
spring.kitex.addr=:8888
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kitex.addr` | —（必填） | 监听地址 |
| `spring.kitex.name` | `kitex` | 写进 server basic info 的服务名 |
| `spring.kitex.compatible-unary-middleware` | `false` | 打开 `server.WithCompatibleMiddlewareForUnary`，thrift 生成的服务需要 |

## 扩展点

`NewServer(c Config, opt OptionsFunc, r RegisterFunc)` 先应用配置生成的 option，再追加
`OptionsFunc` 返回的 option，构建原生 server，最后对原生 server 调用 `RegisterFunc`。
地址无法解析、`OptionsFunc` 返回错误或 `RegisterFunc` 返回错误都算构造期失败，因此启动即失败，
不会拖到第一次调用。

- **RegisterFunc**：只接收原生 `server.Server`。服务需要的依赖通过产生该函数的构造函数注入。
- **OptionsFunc**：接收绑定好的 `Config`，返回原生 option。

## 示例

| 目录 | 展示内容 |
| --- | --- |
| [`example-basic`](example-basic/) | 基础：一个 server；`RegisterFunc` 注册服务并注入 `Greeter`；`OptionsFunc` 提供 server middleware 与 client middleware；业务错误码；优雅停机后端口拒绝连接 |
| [`example-retry`](example-retry/) | 客户端失败重试（kitex core）：按调用的 `callopt.WithRetryPolicy`；一次失败的读调用共三次尝试，不带策略时恰好一次 |
| [`example-tls`](example-tls/) | TLS 归 `OptionsFunc`：服务端 `tls.NewListener` + gonet 传输层，客户端 TLS dialer + gonet 传输层，证书启动时生成，明文客户端握手被拒 |
| [`example-stream`](example-stream/) | Thrift 流式（`kitex -streamx` 生成）：服务端流、客户端流、双向流走 TTHeaderStreaming，流式中间件经 `server.WithStreamOptions` / `client.WithStreamOptions` 安装；自断言以 `io.EOF` 结束每个流且不残留 handler |
| [`example-naming-consul`](example-naming-consul/) | Consul 服务发现（单 server）：`OptionsFunc` 里的 `server.WithRegistry` 完成注册，`client.WithResolver` 客户端按名寻址，停掉原生 server 即注销（需要 docker） |
| [`example-observability`](example-observability/) | 可观测作为 `OptionsFunc` 的 option：`monitor-prometheus` 统计调用并在自己的 HTTP 端点暴露 `kitex_server_throughput` / `kitex_server_latency_us`；`obs-opentelemetry` 的 server/client suite 经 OTLP 把 span 导出到 Jaeger，自断言从 Jaeger 读回 `echo.EchoService/Echo`（需要 docker） |

## 生命周期

无法解析的地址在构造期失败。`Run` 收到就绪信号后开始服务（Kitex 在 `Run` 内部绑定监听器，
端口冲突在这里暴露）；`Stop` 调用原生 `Stop` 并让 `Run` 返回。

## 哪些东西归应用

中间件、服务注册（`server.WithRegistry`）、链路追踪、指标、访问日志、治理都不内置。
需要的话由 `OptionsFunc` 返回原生 `server.Option`。

## 值得知道的边界

- **不内置注册中心与可观测。** starter 构建的是裸原生 server。注册（`server.WithRegistry` /
  `client.WithResolver`）、追踪与指标（`server.WithTracer` / `client.WithTracer`，或
  `kitex-contrib` 模块）、访问日志与治理，都是应用的 `OptionsFunc` 返回的 option。
- **服务注册归应用。** starter 从不注册服务；没有 `RegisterFunc` 时它连 server bean 都不创建。
- **Thrift 生成物归应用。** `kitex_gen/` 与 `kitex`/`thriftgo` 生成器属于应用的构建链；
  starter 既不生成也不携带桩代码。
- **一个进程一个 server。** Kitex 的官方模型是单 server 多 service；多实例负载均衡需要多进程，
  不是多个配置条目。
- **`Stop` 只能调用一次且须先 `Run`。** Kitex 的 `Stop` 只对已经由 `Run` 绑定监听器的 server
  生效，这正好符合 Go-Spring 的生命周期顺序（先运行、后停止）。
