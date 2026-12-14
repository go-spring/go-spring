# starter-kratos/http basic 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

一个配置好的 kratos HTTP server。必填的 `RegisterFunc` 拿到活的 `Server`，通过 `s.HTTP()` 在原生 kratos Router 上挂路由。handler bean 由容器注入；缺少 query 参数时返回原生 kratos `errors.BadRequest`，由默认 error encoder 渲染。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18201
spring.kratos-http.api.name=kratos-http-basic
spring.kratos-http.api.register-func=apiRegister
```

## 手动验证

```bash
curl 'http://127.0.0.1:18201/greet?name=world' ; curl -i 'http://127.0.0.1:18201/greet'
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18201 构建并运行；自测检查问候语和缺名字时的 400。要求 `SMOKE OK` 且端口释放。
