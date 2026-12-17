# starter-goframe/http Observability

[English](README.md) | [中文](README_CN.md)

安装全局可观测性 provider 后，ghttp 会记录请求指标并为每个请求开启服务端 span。
starter 不添加任何开关：由应用安装 provider。

## 展示内容

**1. 指标需要全局 provider。** `gmetric` 在
`otelmetric.NewProvider(...).SetAsGlobal()` 之前是关闭的；该调用还会重新初始化
ghttp 在包初始化时创建的指标。随后 Prometheus reader 在 `/metrics` 暴露它们。

**2. tracing 已内置在 ghttp。** `ghttp.NewServer` 安装的 tracing 中间件使用
`otel.GetTracerProvider()`。默认 provider 不导出；安装带 stdout exporter 的 SDK
provider 后，每个请求都会产生 span。

**3. 自测离线读回两者。** 发送三次 `/hello`，抓取该路由的
`http_server_request_total`，并在 exporter 输出中找到 `/hello` 服务端 span。

**4. 配置驱动的路径是 `starter-otel`。** 手写 provider 是本示例的主题；只想拿到
同一套自动埋点的应用，空导入 `starter-otel` 并设置
`spring.observability.trace.exporter=stdout`（metrics 用 `exporter=none`）即可——
ghttp 读取的是全局 provider，不需要改代码。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-http.obs.addr=127.0.0.1:18084
spring.goframe-http.obs.driver=api
spring.goframe-http.obs.name=goframe-http-obs
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
curl http://127.0.0.1:18084/hello
curl http://127.0.0.1:18084/metrics | grep http_server_request_total
```

span 以 JSON 形式打印在 stdout。

## 冒烟测试

```bash
./check.sh
```

示例自断言抓取到的指标与导出的 span，打印 `SMOKE OK`；脚本检查该标记以及 SIGTERM
优雅停机。全部本地完成，无需 collector。
