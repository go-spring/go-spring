# starter-goframe/gRPC Observability

[English](README.md) | [中文](README_CN.md)

grpcx 给每个服务端安装 tracing 拦截器，但在安装全局 OpenTelemetry provider 之前
它们不会导出任何东西。starter 不添加开关。

## 展示内容

**1. 拦截器本来就在。** `grpcx.Server.New` 串起 `UnaryTracing` 与
`StreamTracing`；它们用 `otel.GetTracerProvider()` 为每次调用开启服务端 span。

**2. 只需安装 provider。** 示例安装带 stdout exporter 和 `WithSyncer` 处理器的
SDK provider，因此每个 span 结束时立即导出。

**3. 自测离线读回 span。** 先发一次成功调用和一次失败调用，再断言 exporter 输出
包含标记为 `SpanKind: 2`（server）的 `example.v1.Greeter/Greet` span。

**4. 配置驱动的路径是 `starter-otel`。** 手写 provider 是本示例的主题；只想拿到
同一套自动 tracing 的应用，空导入 `starter-otel` 并设置
`spring.observability.trace.exporter=stdout` 即可——grpcx 读取的是全局 provider，
不需要改代码。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-grpc.api.addr=127.0.0.1:18091
spring.goframe-grpc.api.driver=api
spring.goframe-grpc.api.name=goframe-grpc-observability
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
grpcurl -plaintext -d '{"value":"world"}' \
  127.0.0.1:18091 example.v1.Greeter/Greet
```

span 以 JSON 形式打印在 stdout。

## 冒烟测试

```bash
./check.sh
```

示例自断言导出的服务端 span，打印 `SMOKE OK`；脚本检查该标记以及 SIGTERM
优雅停机。全部本地完成，无需 collector。
