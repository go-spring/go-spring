# starter-goframe/http 可观测性示例

一个 `:8020` 上的 goframe HTTP 实例，用两种互不依赖外部服务的方式观测：从 Prometheus 端点抓取
请求指标，以及由 OpenTelemetry stdout exporter 打印服务端 span。自测会发三次请求、抓取
`/metrics`，并在退出前断言两份输出。

[English](README.md) | [中文](README_CN.md)

## 演示什么

**1. 指标本来就埋在 ghttp 里，只差一个 provider 把它们变可见。** ghttp 在请求生命周期里记录
`http.server.request.total`、`...duration`、`...body_size`、`...active`，但
`gmetric.IsEnabled()` 为 false 时每次记录都会直接返回。装一个全局 provider 就是全部开关：

```go
exporter, _ := prometheus.New(prometheus.WithoutCounterSuffixes(), prometheus.WithoutUnits())
provider, _ := otelmetric.NewProvider(otelmetric.WithReader(exporter))
provider.SetAsGlobal()
```

`otelmetric.NewProvider` 会重新初始化 ghttp 在包初始化时创建的指标对象，所以它必须在请求开始前
执行（示例在 `gs.RunSmoke` 之前完成）。

**2. 抓取 handler 由 otelmetric 提供。** `otelmetric.PrometheusHandler` 挂在同一实例的
`/metrics`，因此抓取请求自己也走同一个 server，同样被埋点。返回标准 Prometheus 文本格式，
指标名由 goframe 的名字翻译而来：

```
http_server_request_total{error_code="0",http_request_method="GET",http_response_status_code="200",http_route="/hello",otel_scope_name="github.com/gogf/gf/v2/net/ghttp.Server",...} 3
http_server_request_duration_bucket{otel_scope_name="github.com/gogf/gf/v2/net/ghttp.Server",...}
```

`WithoutCounterSuffixes()` 避免名字里的 `.total` 再被追加一个 `_total`。`http_route` 是路由模式
而不是具体 URL，标签基数因此有界。

**3. 链路追踪同样已内置。** `ghttp.NewServer` 会装一个 tracing 中间件：抽取 W3C trace context、
开服务端 span，并用路由名命名。它读 `otel.GetTracerProvider()`；默认 noop provider 下不导出
任何东西。示例装上带 stdout exporter 的 SDK provider，然后断言打印出的 span：

```go
exp, _ := stdouttrace.New(stdouttrace.WithWriter(io.MultiWriter(os.Stdout, observed)))
tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
otel.SetTracerProvider(tp)
```

`WithSyncer` 在 span 结束时立即导出，不依赖批量间隔。输出包含 `"Name": "/hello"` 和
`"SpanKind": 2`（server），`check.sh` 还会从进程 stdout 里再 grep 一次。

**4. starter 在这里没有加任何东西。** 两个缝都是 ghttp/gmetric/OTel 原生的；单个
`RegisterFunc` 只挂了 `/hello` 和 `/metrics`，没有 starter hook，也没有包装。

## 手动验证

终端 1：
```bash
cd starter/starter-goframe/http/example-observability
go run . -manual
```

终端 2：
```bash
curl http://127.0.0.1:8020/hello
# -> Hello, observable!

curl http://127.0.0.1:8020/metrics | grep http_server_request_total
# -> http_server_request_total{...,http_route="/hello",...} 1
```

运行 server 的终端也会为每个请求打印 span JSON。

## 冒烟测试

```bash
./check.sh
```

示例发三次请求，要求 `/hello` 计数器恰好为 `3`，检查抓取结果里的 histogram 与 ghttp
instrumentation scope，要求导出的 span 名与 SpanKind，并检查停机后监听端口已关闭。不需要外部服务。

## 边界

- **只覆盖 HTTP。** goframe 没有内置 gRPC 调用指标；要给 `grpcx` 埋点得自己写 interceptor。
- **stdout 只是演示 exporter。** 生产会用 OTLP/Jaeger 加采样器；示例打印每个 span，并断言打印出的
  JSON。
- **不涉及 collector 或 Prometheus server。** `/metrics` 就是一个普通 HTTP 端点，输出 Prometheus
  文本格式；除示例自己外没有东西抓取它。
- **指标 provider 是进程级、只装一次。** 顺序很重要：必须在请求前设置；运行期替换不在演示范围内。
- **不是 workspace module。** `gogf/otelmetric` v2.10.2 调用 `runtime.Version()`，而工作区统一选的
  `go.opentelemetry.io/contrib` v0.68.0 把它改成了常量。示例在自己的 `go.mod` 里钉 v0.63.0，
  因此 `check.sh` 用 `GOWORK=off` 构建。
