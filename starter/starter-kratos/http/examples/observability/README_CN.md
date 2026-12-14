# starter-kratos/http observability 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

通过 kratos 原生 `tracing` 与 `metrics` middleware 接入 OpenTelemetry，在 `RegisterFunc` 里用 `s.HTTP().Use` 装到 transport，并由 `ctx.Middleware` 执行。span 写入内存 exporter，counter 交给 manual reader，完全离线。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18231
spring.kratos-http.api.name=kratos-http-observability
spring.kratos-http.api.register-func=apiRegister
```

## 手动验证

```bash
curl -i http://127.0.0.1:18231/greet
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18231 构建并运行；自测发送 `traceparent`，回读调用方 trace id 下的 server span，并汇总请求 counter。要求 `SMOKE OK` 且端口释放。
