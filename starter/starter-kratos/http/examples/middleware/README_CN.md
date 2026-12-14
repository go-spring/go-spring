# starter-kratos/http middleware 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

kratos 的两个扩展点合用。两个条目（`api`、`admin`）各选自己的具名 `RegisterFunc` bean，用 `s.HTTP().Use("/*", ...)` 安装原生 middleware；handler 通过 `ctx.Middleware` 执行该链。`OptionsFunc` 提供两个 app 共享的原生 `kratos.Option`——`kratos.Registrar`。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18211
spring.kratos-http.api.name=kratos-http-middleware-api
spring.kratos-http.api.register-func=apiRegister

spring.kratos-http.admin.addr=127.0.0.1:18212
spring.kratos-http.admin.name=kratos-http-middleware-admin
spring.kratos-http.admin.register-func=adminRegister
```

## 手动验证

```bash
curl -i http://127.0.0.1:18211/whoami ; curl -i http://127.0.0.1:18212/whoami
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18211/18212 跑两个实例。自测检查各自 body 与 `X-Instance` 头（具名 `RegisterFunc` 选择加原生 middleware），并确认 registrar 记录两个实例。要求 `SMOKE OK` 且端口释放。
