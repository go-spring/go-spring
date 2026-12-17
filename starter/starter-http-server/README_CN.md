# starter-http-server
[English](README.md) | [中文](README_CN.md)

把 net/http server 作为 Go-Spring starter bean 运行——每个 `${spring.http.<name>}` 条目一个
`gs.Server`,由应用的 `Driver` bean 装配——外加它的 `net/http` 安全中间件家族(构建在
[`cloud/security`](../../cloud/security) 共享身份模型之上)。它是 server starter 家族里的 stdlib
成员:与 `starter-gin`/`starter-echo` 同一套 `Driver` 接缝、同一套 `${driver}` 选择、同一套生命周期;
`spring/gs` 里不再有内置的默认 HTTP server,没配置条目的进程不开端口。

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.http.default-driver` | — | 没写自己 `driver` 的条目都用的 `Driver` bean |
| `spring.http.<name>.addr` | — (必填) | 监听地址;不配置就没有这个 server |
| `spring.http.<name>.driver` | `spring.http.default-driver` | 装配 server 的 `Driver` bean;空表示容器里唯一的那个——出现多个时是歧义错误 |
| `spring.http.<name>.read-timeout` / `write-timeout` / `idle-timeout` | `5s` / `5s` / `60s` | HTTP 超时(read 同时约束读 header) |
| `spring.http.<name>.tls.*` | | 服务端 TLS;`ca-file` 要求客户端证书(mTLS) |

| 中间件 | 作用 |
| --- | --- |
| `Chain(ms...)` | 组合中间件,最外层优先 |
| `Authenticate(v, required)` | 经 `security.TokenValidator` 校验 bearer token,把 `Authentication` 挂到请求 context |
| `Authorize(authorities...)` | 按权限守卫路由(匿名 401 / 缺权限 403) |
| `CORS(cfg)` | 添加 `Access-Control-Allow-*` 响应头,应答 preflight |
| `CSRF(cfg)` | 面向浏览器流的 double-submit-cookie CSRF 防护 |
| `ServerPolicy(label, mgr) (Middleware, error)` | 入站准入 —— 同时也是本请求的 span、指标与访问日志,见「可观测」 |

## 快速开始

```go
import (
    "context"
    "net/http"

    "go-spring.org/cloud/security"
    "go-spring.org/spring/gs"
    StarterHTTPServer "go-spring.org/starter-http-server"
)

type apiDriver struct{ v security.TokenValidator }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
    s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
    if err != nil {
        return nil, err
    }
    mux := s.ServeMux()
    mux.Handle("/api/me", StarterHTTPServer.Chain(
        StarterHTTPServer.Authenticate(d.v, true),
        StarterHTTPServer.Authorize("orders:read"),
    )(http.HandlerFunc(meHandler)))
    return s, nil
}

func init() {
    gs.Provide(func(v security.TokenValidator) StarterHTTPServer.Driver { return &apiDriver{v} }).Name("api")
}
```

```properties
spring.http.api.addr=127.0.0.1:9090
spring.http.api.driver=api
```
服务方法级校验用核心包的 `security.Require`。`starter-gin`、`starter-echo` 不带中间件，
需要时用各框架自己的 handler 类型包一层共享的 `security` 原语
（gin 适配示例见 `starter-luohua/example/security_gin.go`）。可运行、自校验的示例在
[example](example/main.go)。

## 可观测

一个请求的信号来自 `ServerPolicy` —— 与其它每个 starter 现在同一套分工:中间件**声明**这个请求是什么,resilience 发射点据此产出信号。没有别的要装。

(早先有一个独立、可选启用的 `Observe()` 中间件,自己起 span、自己建仪器。它已经删除:两个中间件各持一个 executor,等于两种被观测的方式、一种被准入的方式,而信号本来就归发射点。)

```go
admit, err := StarterHTTPServer.ServerPolicy("http-server::9090", mgr)
if err != nil {
    return err
}
mux.Handle("/api/me", StarterHTTPServer.Chain(
    admit,
    StarterHTTPServer.CORS(cfg),
    StarterHTTPServer.Authenticate(v, true),
)(handler))
```

一次请求产出:

* 一个 server span,名为 `<METHOD> <path>`,带 `http.request.method`、`url.path`,退出时
  再带 `http.response.status_code` 与 `status`;
* `http.server.request.duration`(Float64Histogram,秒)与 `http.server.active_requests`
  (Int64UpDownCounter),label 为 `http.request.method`、`http.response.status_code` 与 `status`;
* 一行访问日志,tag `_app_http_server_access`
  (`log.RegisterAppTag("http_server", "access")`),带 `http.request.method`、`url.path`、
  `http.response.status_code`、`status` 与 `duration_ms`。5xx 为 Warn 行;span 与该行在
  `status` 上一致。

这些命名刻意与 HTTP 家族一致 —— 与 gin、echo、hertz 用的是同一套,因此应用在 stdlib server
与 gin 之间切换时看板不变。span 与指标走 `starter-otel` 安装的全局 OTel;未引入时它们是
no-op,只写访问日志。
