# starter-hertz Example

单实例，接入 OpenTelemetry。可观测性**只配置一次**，在 `spring.observability` 里：`starter-otel`
构造 tracer 与 meter provider，并装进 OpenTelemetry 的进程全局；`starter-actuator` 在它的运维端口上
提供 Prometheus 的 `/metrics` 抓取端点。应用自己要写的只有 HTTP 埋点。hertz 不是 net/http 的 server，
没有 `otelhttp` 可以拿来包路由：埋点直接按 OTel 的 API 手写，四十行左右，读取的就是这些全局对象。
不需要 collector 或 docker：trace 输出到 stdout，指标在进程内抓取。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言两种信号。先发送 W3C `traceparent`，要求响应带回同一个
trace id 和一个新的 span id（服务端用子 span 延续了调用方的链路）；再发几次请求，要求运维端口上的
`/metrics` 文本按路由标签计数。`check.sh` 要求 `SMOKE OK` marker，再要求输出里导出的服务端
span——四个，且第一个以调用方的 trace 为父——最后确认两个端口都已释放。

## 功能

- **链路传播**：入站的 `traceparent` 由配置装好的 propagator 读取；中间件把服务端 span 的上下文
  注入到响应上
- **span 输出到 stdout**：每行一个 JSON span，`{"Name":"GET /api/greet",...}`，由
  `spring.observability.trace.exporter=stdout` 导出
- **Prometheus 指标**：运维端口上的
  `http_server_request_duration_seconds_count{http_route="/api/greet",...}`，和用 `otelhttp`
  埋点的 server 暴露的是同一个序列；`metrics.port=0` 表示不再另起指标端口
- **每种信号都带路由**：中间件把路由名写到 span 和指标上

## 给一个不是 net/http 的 server 做埋点

`otelhttp` 包的是 `http.Handler`；hertz 的 handler 收的是一个 `app.RequestContext`，所以 HTTP 埋点
的四个步骤要自己写出来。每一步读取的都是 `starter-otel` 装好的进程全局对象，这正是“可观测性只配置
一次”的含义：

```go
ctx = prop.Extract(ctx, requestCarrier{c: c}) // 1. 延续调用方的链路
ctx, span := tracer.Start(ctx, method+" "+route, ...) // 2. 服务端 span，带 http.route
prop.Inject(ctx, responseCarrier{c: c})       // 3. 把 span 带回响应
next(ctx, c)                                  // handler
duration.Record(ctx, time.Since(start).Seconds(), ...) // 4. http.server.request.duration
```

直方图按 `otelhttp` 用的名字和单位创建（`http.server.request.duration`、`s`），属性用 `http.route`，
所以抓取到的序列在每个框架上都一样。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8055
spring.hertz.api.driver=api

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

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker 和导出的 span，然后确认优雅退出后 8055、9985
端口不再接受连接。退出码 0 表示通过。不需要 collector 或 docker。
