# starter-http/server 使用说明

[English](USAGE.md) | [中文](USAGE_CN.md)

锚定自校验示例 [examples/basic/](examples/basic/main.go)（`./check.sh` 退出码 0）。

## 1. 快速开始

无外部依赖。

```
go get go-spring.org/starter-http
```

```properties
# conf/app.properties — 一个 net/http server 实例，由下面的 Server bean 装配
spring.http.api.addr=127.0.0.1:9090
```

```go
gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
// apiServer.Build：调 NewInstance，再在 s.ServeMux 上挂路由，每条用下面的 Chain 包起来。
```

Token 来源：注入 `security.TokenValidator`（由 `starter-oauth2-resource-server`
或 `starter-security-jwt` 按配置贡献），或自行实现。

## 2. 配置参考

server 侧的 key 是 `spring.http.<name>.addr`（必填）、`read-timeout`、`write-timeout`、
`idle-timeout` 和 `tls` 块；见 README。

## 3. API

- `Server` / `NewInstance` / `Instance.ServeMux` / `ServerStarter` —— server 接缝，与其他 server
  starter 形状一致。每个条目 `spring.http.<name>` 必须有一个名为 `<name>` 的 `Server` bean；它的
  `Build` 调 `NewInstance`，在 `Instance.ServeMux` 上注册路由，中间件通过
  `Instance.HTTPServer.Handler` 设置。
- `Chain(ms ...Middleware) Middleware` — 组合，最外层优先；规范顺序
  `Chain(CORS, CSRF, Authenticate, Authorize)`。
- `Authenticate(v security.TokenValidator, required bool)` — 缺 token 时
  `required=true` 401、`false` 透传；非法 token 恒 401。
- `Authorize(authorities ...string)` — 匿名 401；已认证但缺任一所需权限
  403；无参数 = 仅要求已认证。
- `ServerPolicy(label, rt) (Middleware, error)` — 入站准入，同时也是本请求的 span + 指标 +
  访问日志；见 §4。
- `CORS(CORSConfig)` / `CSRF(CSRFConfig)` — 见
  [cloud/security DESIGN](../../../cloud/security/README_CN.md) 的约束（wildcard
  × credentials、double-submit-cookie）。

## 4. 运维

安全中间件不产生日志、指标；观测由 server 侧与治理提供。
CSRF cookie 名/头名默认 `csrf_token` / `X-CSRF-Token`，与 gin/echo 壳一致。

一个请求的信号来自 `ServerPolicy`：中间件声明这个请求是什么，resilience 发射点据此产出
信号。

```go
admit, err := httpsvr.ServerPolicy("http-server::9090", rt)
if err != nil {
    return err
}
mux.Handle("/api/me", httpsvr.Chain(
    admit,
    httpsvr.CORS(cfg),
    httpsvr.Authenticate(v, true),
)(handler))
```

一次请求产出：

- 一个 server span，名为 `<METHOD> <route>`——中间件挂在 mux 路由内时取匹配到的 `ServeMux`
  pattern，否则取具体 URL path——属性 `http.request.method`、`url.path`，退出时再带
  `http.response.status_code` 与 `status`；
- 两个指标：`http.server.request.duration`（Float64Histogram，秒）与
  `http.server.active_requests`（Int64UpDownCounter），label 为 `http.request.method`、
  `http.response.status_code` 与 `status`；
- 一行访问日志，tag `_app_http_server_access`（`log.RegisterAppTag("http_server", "access")`），
  字段 `http.request.method`、`url.path`、`http.response.status_code`、`status`、
  `duration_ms`；5xx 为 Warn 行。

命名与 gin/echo/hertz 的 HTTP 族一致，因此同一应用在 stdlib server 与 gin 之间切换时
看板不变。span 与指标走 starter-otel 安装的全局 OTel，未引入时为 no-op，只写访问日志。

## 5. 设计体检表

| 指标 | 数值 |
|------|------|
| 自有配置 key | `spring.http.<name>.addr`、`read-timeout`、`write-timeout`、`idle-timeout`、`tls.*` |
| 前置外部依赖 | 0 |
| bean 数 | 每个配置条目一个 `gs.Server`，由应用的 `Server` bean 装配 |
