# starter-http-server 使用说明

[English](USAGE.md) | [中文](USAGE_CN.md)

锚定自校验示例 [example](example/main.go)(`./check.sh` 退出码 0)。

## 1. 快速开始

无外部依赖。

```
go get go-spring.org/starter-http-server
```

```properties
# conf/app.properties — 一个 net/http server 实例,由下面的 Driver 装配
spring.http.api.addr=127.0.0.1:9090
spring.http.api.driver=api
```

```go
gs.Provide(func(v security.TokenValidator) StarterHTTPServer.Driver { return &apiDriver{v} }).Name("api")
// apiDriver.CreateServer:DefaultDriver{}.CreateServer,再在 s.ServeMux() 上挂路由,
// 每条用下面的 Chain 包起来。
```

Token 来源:注入 `security.TokenValidator`(由 `starter-oauth2-resource-server`
或 `starter-security-jwt` 按配置贡献),或自行实现。

## 2. 配置参考

本 starter 无自有配置 key。server 侧配置(`spring.http.server.addr` /
`readTimeout` / `writeTimeout` / `idleTimeout`)属于 `gs` 内置,见 spring 文档。

## 3. API

- `Driver` / `DefaultDriver` / `NewServer` / `Server.ServeMux` / `Server.SetHandler` —— server 接缝,与其他 server starter 形状一致。
- `Chain(ms ...Middleware) Middleware` — 组合,最外层优先;规范顺序
  `Chain(CORS, CSRF, Authenticate, Authorize)`。
- `Authenticate(v security.TokenValidator, required bool)` — 缺 token 时
  `required=true` 401、`false` 透传;非法 token 恒 401。
- `Authorize(authorities ...string)` — 匿名 401;已认证但缺任一所需权限
  403;无参数 = 仅要求已认证。
- `ServerPolicy(label, mgr) (Middleware, error)` — 入站准入,同时也是本请求的 span + 指标 +
  访问日志(两者走同一个 executor);见 §4。
- `CORS(CORSConfig)` / `CSRF(CSRFConfig)` — 见
  [cloud/security DESIGN](../../cloud/security/README_CN.md) 的约束(wildcard
  × credentials、double-submit-cookie)。

## 4. 运维

安全中间件不产生日志、指标;观测由 server 侧与治理（`各策略根`）提供。
CSRF cookie 名/头名默认 `csrf_token` / `X-CSRF-Token`,与 gin/echo 壳一致。

一个请求的信号来自 `ServerPolicy` —— 与其它每个 starter 同一套分工:中间件**声明**
这个请求是什么,resilience 发射点据此产出信号。(早先有一个可选启用的 `Observe()`
中间件,自己起 span、自己建仪器;它已删除 —— 两个中间件各持一个 executor,等于两种被观测
的方式、一种被准入的方式。)

```go
admit, err := httpsvr.ServerPolicy("http-server::9090", mgr)
if err != nil {
    return err
}
mux.Handle("/api/me", httpsvr.Chain(
    admit,
    httpsvr.CORS(cfg),
    httpsvr.Authenticate(v, true),
)(handler))
```

一次请求产出:

- 一个 server span,名为 `<METHOD> <path>`,属性 `http.request.method`、`url.path`,退出时
  再带 `http.response.status_code` 与 `status`;
- 两个指标:`http.server.request.duration`(Float64Histogram,秒)与
  `http.server.active_requests`(Int64UpDownCounter),label 为 `http.request.method`、
  `http.response.status_code` 与 `status`;
- 一行访问日志,tag `_app_http_server_access`(`log.RegisterAppTag("http_server", "access")`),
  字段 `http.request.method`、`url.path`、`http.response.status_code`、`status`、
  `duration_ms`;5xx 为 Warn 行。

命名刻意与 gin/echo/hertz 的 HTTP 族一致,因此同一应用在 stdlib server 与 gin 之间切换时
看板不变。span 与指标走 starter-otel 安装的全局 OTel,未引入时为 no-op,只写访问日志。

## 5. 设计体检表

| 指标 | 数值 |
|------|------|
| 自有配置 key | 0 |
| 前置外部依赖 | 0 |
| bean 数 | 0(纯库) |
