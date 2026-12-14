# starter-kratos/grpc middleware 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

kratos 的两个扩展点合用。两个条目（`api`、`admin`）各选自己的具名 `RegisterFunc` bean，并用 `s.GRPC().Use("/*", ...)` 安装原生 kratos middleware，在响应头写 `x-instance`。`OptionsFunc` 提供原生 `kratos.Option`——一个 `kratos.Registrar`——两个 `kratos.App` 启动时都注册到共享 recorder。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-grpc.api.addr=127.0.0.1:18111
spring.kratos-grpc.api.name=kratos-grpc-middleware-api
spring.kratos-grpc.api.register-func=apiRegister

spring.kratos-grpc.admin.addr=127.0.0.1:18112
spring.kratos-grpc.admin.name=kratos-grpc-middleware-admin
spring.kratos-grpc.admin.register-func=adminRegister
```

## 手动验证

```bash
grpcurl -plaintext -d '{}' 127.0.0.1:18111 middleware.Tag/Get ; grpcurl -plaintext -d '{}' 127.0.0.1:18112 middleware.Tag/Get
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18111/18112 跑两个实例。自测证明每个实例跑了各自的具名 `RegisterFunc` bean、原生 middleware 写入了 `x-instance`，且 `OptionsFunc` registrar 记录了两个配置名。要求 `SMOKE OK` 且端口释放。
