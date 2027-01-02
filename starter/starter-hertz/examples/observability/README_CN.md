# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

单实例，接入 OpenTelemetry。可观测性**只配置一次**，在 `spring.observability` 里：`starter-otel`
构造 tracer 与 meter provider，并装进 OpenTelemetry 的进程全局；`starter-actuator` 在它的运维端口上
提供 Prometheus 的 `/metrics` 抓取端点。应用自己要写的只有 HTTP 埋点。hertz 不是 net/http 的 server，
但它自带的 `adaptor.HertzHandler` 能把 `http.Handler` 接到 hertz 路由上，所以埋点是
`adaptor.HertzHandler` 包住 `otelhttp.NewHandler`，和 gin、echo 同形。
不需要 collector 或 docker：trace 输出到 stdout，指标在进程内抓取。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言两种信号。先发送 W3C `traceparent`，要求响应带回同一个
trace id 和一个新的 span id（服务端用子 span 延续了调用方的链路）；再发几次请求，要求运维端口上的
`/metrics` 文本按路由标签计数。`check.sh` 要求退出码为 0，再要求输出里导出的服务端
span——四个，且第一个以调用方的 trace 为父——最后确认两个端口都已释放。

## 功能

- **链路传播**：入站的 `traceparent` 由 otelhttp 用配置装好的 propagator 读取；`greet` 把服务端
  span 的上下文注入到响应上
- **span 输出到 stdout**：每行一个 JSON span，`{"Name":"GET /api/greet",...}`，由
  `spring.observability.trace.exporter=stdout` 导出
- **Prometheus 指标**：运维端口上的
  `http_server_request_duration_seconds_count{http_route="/api/greet",...}`，和用 `otelhttp`
  埋点的 server 暴露的是同一个序列；`metrics.port=0` 表示不再另起指标端口
- **每种信号都带路由**：示例设置 `http.Request.Pattern`，otelhttp 把这个路由同时写到 span 和指标上

## 经 net/http 适配器做埋点

`adaptor.HertzHandler` 接收的是 `http.Handler`，所以 `otelhttp.NewHandler` 能像在 gin、echo 上那样包住
路由。适配器不会设置 `http.Request.Pattern`，而 otelhttp 从它取 `http.route`，所以包一层在埋点开始前
把它设上：

```go
handler := otelhttp.NewHandler(http.HandlerFunc(greet), "GET "+greetRoute)
s.Hertz.GET(greetRoute, adaptor.HertzHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	r.Pattern = greetRoute
	handler.ServeHTTP(w, r)
})))
```

## 配置

`conf/app.properties`：

```properties
spring.hertz.api.addr=127.0.0.1:8055

spring.observability.enable=true
spring.observability.service-name=hertz-observability-example
spring.observability.trace.exporter=stdout
spring.observability.trace.sampler-ratio=1.0
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics

spring.actuator.addr=127.0.0.1:9985
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/observability
go run . -manual
```

终端 2，执行验证命令：
```bash
TRACE="00-$(printf '1%.0s' {1..32})-$(printf '1%.0s' {1..16})-01"   # any 32-hex trace id + 16-hex span id
curl -i -H "traceparent: ${TRACE}" http://127.0.0.1:8055/api/greet
# -> 200，响应头 traceparent 的 trace id 相同、span id 是新的

curl -s http://127.0.0.1:9985/metrics | grep 'http_server_request_duration_seconds_count'
# -> ...http_route="/api/greet"...，计数等于目前为止的请求数
```

终端 1 同时会为每个请求打印一行 JSON span。

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Run` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求退出码为 0，并要求导出的 span，然后确认优雅退出后 8055、9985
端口不再接受连接。退出码 0 表示通过。不需要 collector 或 docker。
