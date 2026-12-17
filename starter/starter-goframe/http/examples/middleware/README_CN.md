# starter-goframe/http Middleware

[English](README.md) | [中文](README_CN.md)

starter 不安装任何中间件。本示例展示由应用拥有整条链：request-id、CORS，以及
goframe 原生的 panic 恢复。

## 展示内容

**1. 中间件属于 Driver。** `group.Middleware(requestID, cors)` 对该组内每个
路由生效；每个中间件调用 `r.Middleware.Next()`。

**2. 响应头来自中间件链。** `X-Request-Id` 与 `Access-Control-Allow-Origin` 在
处理器执行前设置。

**3. ghttp 自己恢复 panic。** 路由 panic 由 goframe 原生的路由级 recover 捕获，
返回 500（`exception recovered: boom`），服务端继续工作。手写在路由外的 recovery
中间件看不到该 panic，因此本示例刻意不添加它。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18082
spring.goframe-http.api.driver=api
spring.goframe-http.api.name=goframe-http-middleware
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
curl -i http://127.0.0.1:18082/hello
curl -i http://127.0.0.1:18082/panic
curl http://127.0.0.1:18082/hello   # 仍在服务
```

## 冒烟测试

```bash
./check.sh
```

示例自断言响应头、500 panic 路径与服务存活，打印 `SMOKE OK`；脚本检查该标记
以及 SIGTERM 优雅停机。无需外部服务。
