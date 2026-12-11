# starter-kitex

[English](README.md) | [中文](README_CN.md)

`starter-kitex` 把每个 `${spring.kitex.<name>}` 条目变成一个 Kitex server bean，并导出为 `gs.Server`。
starter 不注册任何服务、不装任何拦截器或中间件：整个装配归 `Driver`。内置的 `DefaultDriver` 是标准装配
（按条目配置构建的裸 `server.Server`（不带中间件、注册中心、可观测））；应用需要注册服务或加原生 option 时，提供自己的 `Driver` bean。

```go
import StarterKitex "go-spring.org/starter-kitex"

type apiDriver struct {
	StarterKitex.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	return svr, echoservice.RegisterService(svr.Kitex(), &EchoServiceImpl{})
}

func init() {
	gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("kitexApiDriver")
}
```

```properties
spring.kitex.api.addr=:8888
spring.kitex.api.driver=kitexApiDriver
```

## 配置

按实例，前缀 `spring.kitex.<name>`：

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kitex.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.kitex.<name>.addr` | —（必填） | 监听地址；不配置则该实例不存在 |
| `spring.kitex.<name>.name` | `kitex` | 写进 server basic info 的服务名 |
| `spring.kitex.<name>.compatible-unary-middleware` | `false` | 打开 `server.WithCompatibleMiddlewareForUnary`，thrift 生成的服务需要 |

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再在 `Server.Kitex()` 上注册服务。
- **替换**：调用 `Config.ServerOptions`，追加自己的 option（`server.WithSuite` / `WithRegistry` / `WithRegistryInfo` 等），构建 server 后通过 `StarterKitex.NewServer(cfg, server)` 返回。

## 示例

| 目录 | 展示内容 |
| --- | --- |
| [`example-basic`](example-basic/) | 基础：两个 addr/name 不同的实例；基于注入 bean 的 REPLACE 与 ADD 两种 Driver 形态；server middleware 与 client middleware 各一；业务错误码；优雅停机后端口拒绝连接 |
| [`example-retry`](example-retry/) | 客户端失败重试（kitex core）：按调用的 `callopt.WithRetryPolicy`；一次失败的读调用共三次尝试，不带策略时恰好一次 |
| [`example-tls`](example-tls/) | TLS 归 Driver：服务端 `tls.NewListener` + gonet 传输层，客户端 TLS dialer + gonet 传输层，证书启动时生成，明文客户端握手被拒 |
| [`example-stream`](example-stream/) | Thrift 流式（`kitex -streamx` 生成）：服务端流、客户端流、双向流走 TTHeaderStreaming，流式中间件经 `server.WithStreamOptions` / `client.WithStreamOptions` 安装；自断言以 `io.EOF` 结束每个流且不残留 handler |
| [`example-naming-consul`](example-naming-consul/) | Consul 服务发现：两个实例用同一服务名经 `server.WithRegistry` 注册，`client.WithResolver` 客户端经负载均衡命中两者；停掉一个后注销，只有另一个应答（需要 docker） |
| [`example-observability`](example-observability/) | 可观测作为 Driver 的 option：`monitor-prometheus` 统计调用并在自己的 HTTP 端点暴露 `kitex_server_throughput` / `kitex_server_latency_us`；`obs-opentelemetry` 的 server/client suite 经 OTLP 把 span 导出到 Jaeger，自断言从 Jaeger 读回 `echo.EchoService/Echo`（需要 docker） |

## 生命周期

无法解析的地址在构造期失败。`Run` 收到就绪信号后开始服务（Kitex 在 `Run` 内部绑定监听器，端口冲突在这里暴露）；`Stop` 调用原生 `Stop` 并让 `Run` 返回。

## 哪些东西归应用

中间件、服务注册（`server.WithRegistry`）、链路追踪、指标、访问日志、治理都不内置。需要的话在自己的 Driver 里传原生 `server.Option`。

## 值得知道的边界

- **不内置注册中心与可观测。** starter 构建的是裸原生 server。注册（`server.WithRegistry` / `client.WithResolver`）、追踪与指标
  （`server.WithTracer` / `client.WithTracer`，或 `kitex-contrib` 模块）、访问日志与治理，都由应用的 Driver 以 option 形式传入。
- **服务注册归 Driver。** starter 从不注册服务，因此内置 `DefaultDriver` 起的 server 不提供任何服务。可在 `Server.Kitex()` 上注册（ADD），
  或用 `Config.ServerOptions` 自行构建后交给 `NewServer`（REPLACE）。
- **Thrift 生成物归应用。** `kitex_gen/` 与 `kitex`/`thriftgo` 生成器属于应用的构建链；starter 既不生成也不携带桩代码。
- **每个条目是独立 server。** 与 tRPC 的“一进程一个框架配置文件”不同，`${spring.kitex.<name>}` 各条目互不共享：
  各自有 Driver、addr、name 与原生 option，并行运行。
- **`Stop` 只能调用一次且须先 `Run`。** Kitex 的 `Stop` 只对已经由 `Run` 绑定监听器的 server 生效，这正好符合
  Go-Spring 的生命周期顺序（先运行、后停止）。
