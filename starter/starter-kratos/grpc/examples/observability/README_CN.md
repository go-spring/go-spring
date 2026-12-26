# starter-kratos/grpc observability 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

通过 kratos 原生 `tracing` 与 `metrics` middleware 接入 OpenTelemetry，在 `Server` bean 里用 `Instance.GRPC.Use` 装到 transport 上。tracer provider 把 span 写入内存 exporter，manual metric reader 收集 counter；二者在应用启动前设为 OTel 全局，因此完全离线。

## 配置

```properties

spring.kratos-grpc.api.addr=127.0.0.1:18131
spring.kratos-grpc.api.name=kratos-observability
```

## 手动验证

```bash
grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18131 example.v1.Greeter/Greet
```

`smoke.Run` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18131 构建并运行；自测发送 `traceparent`，回读调用方 trace id 下的 server span，并从 manual reader 汇总请求 counter。要求退出码为 0 且端口释放。
