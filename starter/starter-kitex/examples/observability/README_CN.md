# starter-kitex 可观测性示例

一次 Kitex 调用，用两种方式观测，全部由 `Server` bean 以原生 option 安装：
`kitex-contrib/monitor-prometheus` 提供的 Prometheus 指标，以及
`kitex-contrib/obs-opentelemetry` 提供的 OpenTelemetry 链路追踪（span 经标准 stdout
exporter 打到标准输出）。示例完全离线，starter 与服务代码都不关心后端是什么。

[English](README.md) | [中文](README_CN.md)

## 学到什么

**1. 可观测就是 `Server` bean 里的一个 `server.Option`。** starter 构建裸 server；`Server` bean
把两个 contrib suite 交给 `NewInstance`，由它追加在配置生成的 option 之后：

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	opts := []server.Option{
		server.WithTracer(prometheus.NewServerTracer("127.0.0.1:9090", "/metrics",
			prometheus.WithEnableGoCollector(true))),
	}
	opts = append(opts, tracing.NewServerSuite().Options()...)
	instance, err := StarterKitex.NewInstance(config, opts...) // the configured options, then these
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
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

**3. 导出器由示例安装，suite 管调用钩子。** `main` 用 `stdouttrace` 和 `sdktrace.NewTracerProvider`
安装全局 tracer provider，并把全局 propagator 设为 `propagation.TraceContext{}`；
`tracing.NewServerSuite()` 与 `tracing.NewClientSuite()` 各自返回原生 option，
安装 OpenTelemetry 中间件和 TTHeader/HTTP2 meta handler。两端都要装 suite：只有 span 上下文随请求传输，
客户端 span 与服务端 span 才会落进同一条 trace。

```go
exp, err := stdouttrace.New(stdouttrace.WithPrettyPrint())
tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
otel.SetTracerProvider(tp)
otel.SetTextMapPropagator(propagation.TraceContext{})
```

**4. 导出的 span 就是生成代码的调用名。** 服务端 span 名为
`<thrift namespace>.<service>/<method>`——这里是 `echo.EchoService/Echo`——并带有
`rpc.system=kitex`、`rpc.service`、`rpc.method`。span 由进程内的 stdout exporter 打印出来。

**5. suite 需要兼容的 unary 中间件链。** starter 自行构建原生 server，没有走生成的 `NewServer`，
所以配置要打开 `compatible-unary-middleware`。

## 代码结构

- `idl/echo.thrift`：服务定义
- `kitex_gen/`：生成的桩代码
- `main.go`：`Server` bean、handler、stdout exporter 与自断言
- `conf/app.properties`：server 的 addr、name 与 `compatible-unary-middleware`

## 配置

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-observability
spring.kitex.compatible-unary-middleware=true
```

示例完全离线，不需要外部服务或 docker。

## 自断言内容

- 三次 `Echo` 调用成功；
- `GET http://127.0.0.1:9090/metrics` 包含 `kitex_server_throughput`、
  `method="Echo"` 与 `status="succeed"` 标签、`kitex_server_latency_us_bucket` 和
  `go_goroutines`，且成功吞吐计数至少为 4（就绪探测一次加三次断言调用）；
- `check.sh` 额外断言标准输出包含 `echo.EchoService/Echo` 服务端 span 和
  `_app_kitex_access` 访问日志行。

## 手动验证

在示例目录启动：

```bash
cd starter/starter-kitex/examples/observability
go run . -manual
```

标准输出里能看到服务端 span 和访问日志行；服务保持运行时，另开终端查看指标：

```bash
curl 127.0.0.1:9090/metrics | grep kitex_server
```

按 `Ctrl+C` 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 运行示例，并 grep 标准输出里的服务端 span 和访问日志行；
示例自断言指标，失败时非零退出。不需要任何外部服务。

## 重新生成 Thrift 桩代码

修改 `idl/echo.thrift` 后：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./idl/gen.sh
```
