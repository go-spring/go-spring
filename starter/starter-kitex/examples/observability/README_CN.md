# starter-kitex 可观测性示例

一次 Kitex 调用，用两种方式观测，全部由 `Driver` 以原生 option 安装：
`kitex-contrib/monitor-prometheus` 提供的 Prometheus 指标，以及
`kitex-contrib/obs-opentelemetry` 提供的 OpenTelemetry 链路追踪（OTLP 导出到 Jaeger）。
starter 与服务代码都不关心后端是什么。

[English](README.md) | [中文](README_CN.md)

## 学到什么

**1. 可观测就是 `Driver` 里的一个 `server.Option`。** starter 构建裸 server；这个函数
Driver 的 `options` 返回两个 contrib suite，starter 把它们追加在配置生成的 option 之后：

```go
gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("api")

// options is the native option list the server is built with.
func (apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	opts := []server.Option{
		server.WithTracer(prometheus.NewServerTracer("127.0.0.1:9090", "/metrics",
			prometheus.WithEnableGoCollector(true))),
	}
	return append(opts, tracing.NewServerSuite().Options()...), nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, _ := apiDriver{}.options(c)
	srv, err := StarterKitex.NewServer(c, opts...) // the configured options, then these
	if err != nil {
		return nil, err
	}
	if err := echoservice.RegisterService(srv.Server(), &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return srv, nil
}
```

**2. Prometheus tracer 自己起 HTTP 端点。** `NewServerTracer(addr, path, opts...)` 返回一个
`stats.Tracer`，在 `addr` 上起 HTTP server，并把 `path` 注册到 `http.DefaultServeMux`。它每个进程只能创建
一次。指标名来自 `monitor-prometheus/tracer.go`：

| 指标 | 类型 | 标签 |
| --- | --- | --- |
| `kitex_server_throughput` | counter | `caller`、`callee`、`method`、`status`、`retry` |
| `kitex_server_latency_us` | histogram | 同上 |

`status` 取值 `succeed` 或 `error`。打开 `WithEnableGoCollector(true)` 后端点还会带上 Go 运行时指标，
例如 `go_goroutines`。

**3. provider 管导出，suite 管调用钩子。** `provider.NewOpenTelemetryProvider` 安装全局 tracer provider
和 OTLP gRPC exporter；`tracing.NewServerSuite()` 与 `tracing.NewClientSuite()` 各自返回原生 option，
安装 OpenTelemetry 中间件和 TTHeader/HTTP2 meta handler。两端都要装 suite：只有 span 上下文随请求传输，
客户端 span 与服务端 span 才会落进同一条 trace。

```go
p := provider.NewOpenTelemetryProvider(
    provider.WithServiceName("starter-kitex-examples/observability"),
    provider.WithExportEndpoint("127.0.0.1:4317"),
    provider.WithEnableTracing(true),
    provider.WithEnableMetrics(false), // 指标由 Prometheus tracer 负责
    provider.WithInsecure(),
)
```

**4. 导出的 span 就是生成代码的调用名。** 服务端 span 名为
`<thrift namespace>.<service>/<method>`——这里是 `echo.EchoService/Echo`——并带有
`rpc.system=kitex`、`rpc.service`、`rpc.method`。Jaeger 按配置的 `service.name` 建索引。

**5. suite 需要兼容的 unary 中间件链。** starter 自行构建原生 server，没有走生成的 `NewServer`，
所以配置要打开 `compatible-unary-middleware`。

## 代码结构

- `idl/echo.thrift`：服务定义
- `kitex_gen/`：生成的桩代码
- `main.go`：扩展函数、handler 与自断言
- `docker-compose.yml`：Jaeger 1.76，OTLP gRPC collector 监听 4317

## 配置

```properties
spring.kitex.addr=127.0.0.1:8893
spring.kitex.driver=api
spring.kitex.name=echo-observability
spring.kitex.compatible-unary-middleware=true
```

示例跑在宿主机；`JAEGER_OTLP_ADDR`（默认 `127.0.0.1:4317`）指向 collector。

## 自断言内容

- 三次 `Echo` 调用成功；
- `GET http://127.0.0.1:9090/metrics` 包含 `kitex_server_throughput`、
  `method="Echo"` 与 `status="succeed"` 标签、`kitex_server_latency_us_bucket` 和
  `go_goroutines`，且成功吞吐计数至少为 4（就绪探测一次加三次断言调用）；
- 轮询 Jaeger 的 `/api/traces?service=starter-kitex-examples/observability`，`data` 非空，
  且包含 `echo.EchoService/Echo` 服务端 span（`span.kind=server`），以等待批量导出器刷盘。

## 手动验证

终端 1，启动并保持 Jaeger：

```bash
docker-compose -p starter-kitex-observability -f docker-compose.yml up -d jaeger
```

终端 2，启动示例：

```bash
cd starter/starter-kitex/examples/observability
go run . -manual
```

终端 3：

```bash
curl 127.0.0.1:9090/metrics | grep kitex_server
open http://127.0.0.1:16686          # 选择 starter-kitex-examples/observability
```

`Ctrl+C` 停止服务，然后
`docker-compose -p starter-kitex-observability -f docker-compose.yml down -v`。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 启动 Jaeger、等待 UI 端口、运行示例，并由 lib 清理 compose 项目。
示例自断言指标与链路追踪，失败时非零退出。需要 docker；没有 docker 时优雅跳过。

## 重新生成 Thrift 桩代码

修改 `idl/echo.thrift` 后：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```
