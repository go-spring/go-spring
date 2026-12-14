# starter-kratos/grpc basic 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

一个配置好的 kratos gRPC server。必填的 `RegisterFunc` bean 拿到活的 `Server`，通过 `s.GRPC()` 在原生 transport 上注册手写 unary 服务。handler bean 由容器注入，展示应用 bean 图如何经 starter 到达 transport。业务失败以原生 gRPC status code 返回。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18101
spring.kratos-grpc.api.name=kratos-basic
spring.kratos-grpc.api.register-func=apiRegister
```

## 手动验证

```bash
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:18101 basic.Greeter/Greet
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

构建并运行示例（端口 18101）；自测调用服务，检查问候语和空名字时的 `InvalidArgument`，最后要求 `SMOKE OK` 且端口已释放。
