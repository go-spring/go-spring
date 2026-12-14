# starter-kratos/grpc stream 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

一个 kratos server 上覆盖三种 gRPC streaming：server-streaming（`Feed`）、client-streaming（`Collect`）和双向（`Chat`）。服务是手写 `grpc.ServiceDesc`，无需 protoc；客户端直接用 `grpc.ClientConn.NewStream`。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18121
spring.kratos-grpc.api.name=kratos-stream
spring.kratos-grpc.api.register-func=apiRegister
```

## 手动验证

```bash
grpcurl -plaintext -d '{"value":"x"}' 127.0.0.1:18121 stream.Echo/Feed
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18121 构建并运行；自测用原始 gRPC stream 驱动每种 streaming 形状并断言消息序列。要求 `SMOKE OK` 且端口释放。
