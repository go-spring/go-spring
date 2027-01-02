# starter-echo Example

[English](README.md) | [中文](README_CN.md)

一个接了 OpenTelemetry 的实例。可观测性**只配置一次**，在 `spring.observability` 里：`starter-otel`
构建 tracer 与 meter provider，并把它们装成 OpenTelemetry 的进程级全局对象；`starter-actuator`
在自己的运维端口上提供 Prometheus 的 `/metrics` 抓取端点。应用要写的只有 HTTP 埋点——引擎上的一段中间件链（自定义 span 名、
`otelhttp` 中间件与 `traceparent` 响应头），它们读取这些全局对象。不需要 collector 或 docker：trace 输出到 stdout，指标在进程内
抓取。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言两种信号。它发送一个 W3C `traceparent`，要求响应带上
trace id 相同、span id 全新的 `traceparent`（server 用子 span 延续了调用方的链路）；然后再发几个请求，
要求运维端口上的 `/metrics` 文本在路由标签下计数。`check.sh` 要求退出码为 0，接着要求输出里
有导出的 server span——四条，第一条以调用方的 trace 为父——最后确认两个端口都已释放。

## 功能

- **链路传播**：入站的 `traceparent` 由 `w3c` propagator 读取；`traceparentResponse` 中间件把 server
  span 的上下文注入响应
- **span 输出到 stdout**：每行一个 JSON span，`{"Name":"GET /api/greet",...}`，由
  `spring.observability.trace.exporter=stdout` 导出
- **Prometheus 指标**：运维端口上的 `http_server_request_duration_seconds_count{http_route="/api/greet",...}`；
  `metrics.port=0` 表示不再起第二个指标服务
- **每个信号都带路由**：中间件在 `otelhttp` 启动前设置 `http.Request.Pattern`，因此 span 和指标都带
  `http.route`

## 为什么包引擎，而不是逐个包路由

`otelhttp.NewMiddleware` 返回标准的 `func(http.Handler) http.Handler`，`echo.WrapMiddleware` 把它变成
echo 中间件。在 echo 上，它包装的 writer **就是**处理器真正写入的那个：echo 的 `Response` 叠在它上面，
把状态和字节数报给它，所以记录到的状态码和 body 大小都是真实的。因此引擎上的一个中间件就能埋点所有
路由，现有的和将来加的：

```go
e.Use(echo.MiddlewareFunc(func(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.Request().URL.Path == route {
			c.Request().Pattern = route
		}
		return next(c)
	}
}), echo.WrapMiddleware(otelhttp.NewMiddleware(operation,
	otelhttp.WithSpanNameFormatter(spanName))), traceparentResponse)

e.GET(route, echo.WrapHandler(http.HandlerFunc(greet)))
```

有两件事要显式做。中间件在 echo 路由之前运行，这时还不知道路由模式：这个示例只有一条路由，
所以预先设置 `http.Request.Pattern`，`spanName` 把 span 命名为 `"<方法> <路径>"`。另外这个版本的
`otelhttp` 不会把 span 上下文放到响应上，所以由运行在 span 内部的 `traceparentResponse` 用全局
propagator 来注入。

## 配置

`conf/app.properties`：

```properties
spring.echo.api.addr=127.0.0.1:8042

spring.observability.enable=true
spring.observability.service-name=echo-observability-example

spring.observability.trace.exporter=stdout
spring.observability.trace.sampler-ratio=1.0

spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics

spring.actuator.addr=127.0.0.1:9984
```

所有键都在 `spring.observability` 和 `spring.actuator` 之下；starter 自己没有可观测性配置键。HTTP
中间件是应用要写的那一行代码。

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-echo/examples/observability
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' \
  http://127.0.0.1:8042/api/greet
# -> 200，响应带 traceparent 头，trace id 相同、span id 全新

curl -s http://127.0.0.1:9984/metrics | grep http_server_request_duration_seconds_count
# -> ...http_route="/api/greet"...，计数为此前发出的请求数
```

导出的 span 在终端 1 的输出里：每个请求一行 `{"Name":"GET /api/greet",...}` JSON。验证完后按 Ctrl+C
停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Run` 自断言链路传播和指标，
最后打印 `SMOKE OK`；`check.sh` 要求退出码为 0，接着要求输出里有导出的 server span——应用读不到
自己的 stdout——并确认优雅退出后 8042 和 9984 端口不再接受连接。退出码 0 表示通过。不需要任何外部
服务。
