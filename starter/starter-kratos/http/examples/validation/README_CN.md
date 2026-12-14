# starter-kratos/http validation 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

业务代码之前的请求校验。JSON 解码失败、缺字段、越界值都由 handler 返回原生 kratos 400；`/stats` 路由证明只有通过校验的请求增加了业务计数器。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-http.api.addr=127.0.0.1:18221
spring.kratos-http.api.name=kratos-http-validation
spring.kratos-http.api.register-func=apiRegister
```

## 手动验证

```bash
curl -i -X POST -d '{"name":"world","age":30}' http://127.0.0.1:18221/greet ; curl -s http://127.0.0.1:18221/stats
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18221 构建并运行；自测发送一个合法和三个非法 payload，再断言 `/stats` 恰好显示一次已处理请求。要求 `SMOKE OK` 且端口释放。
