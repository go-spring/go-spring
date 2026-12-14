# starter-kratos/grpc observability 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

通过 kratos 原生 `tracing` 与 `metrics` middleware 接入 OpenTelemetry，在 `RegisterFunc` 里用 `s.GRPC().Use` 装到 transport 上。tracer provider 把 span 写入内存 exporter，manual metric reader 收集 counter；二者在应用启动前设为 OTel 全局，因此完全离线。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18131
spring.kratos-grpc.api.name=kratos-observability
spring.kratos-grpc.api.register-func=apiRegister
```

## 手动验证

```bash
grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18131 obs.Echo/Echo
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18131 构建并运行；自测发送 `traceparent`，回读调用方 trace id 下的 server span，并从 manual reader 汇总请求 counter。要求 `SMOKE OK` 且端口释放。
