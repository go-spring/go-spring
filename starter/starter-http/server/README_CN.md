# starter-http/server

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 `net/http` server：每个配置条目一个 server。starter 决定有哪些 server、
监听在哪里、怎么超时；应用的 `Server` bean 负责装配每个 server，并注册自己的路由与中间件。同一个
包还带了一套 `net/http` 安全中间件——构建在 [`cloud/security`](../../../cloud/security) 共享身份
模型之上的 bearer 认证、权限校验、CORS 与 CSRF——以及入站治理过滤器。设计说明见包文档
（`go doc go-spring.org/starter-http/server`）。

没有配置条目的进程不开端口。零配置的路径是 `gs.ListenAndServe(addr, h)`：`gs.Run` 加一个朴素的
`net/http` server，不读属性、不带 TLS 和中间件；那些都在这里。

## 快速开始

```go
type apiServer struct{ v security.TokenValidator }

func (s *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	instance, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.ServeMux.Handle("/api/me", StarterHTTPServer.Chain(
		StarterHTTPServer.Authenticate(s.v, true),
		StarterHTTPServer.Authorize("orders:read"),
	)(http.HandlerFunc(me)))
	return instance, nil
}

func init() {
	gs.Provide(func(v security.TokenValidator) StarterHTTPServer.Server { return &apiServer{v} }).Name("api")
}
```

```properties
spring.http.api.addr=127.0.0.1:9090
```

## 配置

### `spring.http.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.http.<name>.addr` | — (必填) | 监听地址；不配置就没有这个 server |
| `spring.http.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.http.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.http.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.http.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.http.<name>.tls.cert-file` | | 服务端证书 |
| `spring.http.<name>.tls.key-file` | | 服务端私钥 |
| `spring.http.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

server bean 名为 `<name>`。

## 装配 server

`Server` 是唯一的代码接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server；starter 再把它包成条目的
`ServerStarter`，由它负责生命周期。每个条目 `spring.http.<name>` 必须有且只有一个 `Server` bean，
名字就是 `<name>`；没有就构造失败。没有选择键。内建的 `NewInstance`——空的 `http.ServeMux`、按
`Config` 配好的 `http.Server`、TLS 的标准装配——不注册成 bean，应用的 `Server` bean 在 `Build`
里调它，再在返回的 mux 上注册路由。`Server` 是 bean，所以路由需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在 `Instance.ServeMux` 上注册路由，再用中间件包住
  `Instance.HTTPServer.Handler`。快速开始就是这个形态。
- **替换。** 按自己的方式构建 `Instance`——自己的 `http.ServeMux`、自己的 `*http.Server`、包一层的
  listener——从 `Server` bean 里直接返回它。标准装配会做的事就都归你了；生命周期仍由 starter 负责（`Run` 在就绪信号前绑定，`Stop` 排空）。

server 之间的差异放 `Config`；路由不同的 server 就是另一个 `Server` bean。不要在 `Server` bean
里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 中间件

`Middleware` 把一个 `http.Handler` 包成另一个。下面的过滤器用 `Chain` 组合起来，结果挂到
`Instance.HTTPServer.Handler` 上：

```go
instance.HTTPServer.Handler = StarterHTTPServer.Chain(
	StarterHTTPServer.CORS(corsCfg),
	StarterHTTPServer.Authenticate(v, true),
	StarterHTTPServer.Authorize("orders:read"),
)(instance.ServeMux)
```

| 中间件 | 作用 |
| --- | --- |
| `Chain(ms...)` | 组合中间件，最外层优先 |
| `Authenticate(v, required)` | 经 `security.TokenValidator` 校验 bearer token，把 `Authentication` 挂到请求 context |
| `Authorize(authorities...)` | 按权限守卫路由（匿名 401 / 缺权限 403） |
| `CORS(cfg)` | 添加 `Access-Control-Allow-*` 响应头，应答 preflight |
| `CSRF(cfg)` | 面向浏览器流的 double-submit-cookie CSRF 防护 |
| `ServerPolicy(label, rt) (Middleware, error)` | 入站准入，同时也是本请求的 span、指标与访问日志；见「可观测」 |

规范顺序是 `Chain(CORS, CSRF, Authenticate, Authorize)`，这样调用方会先被识别，再做权限判断。
服务方法内部的校验，用 `cloud/security` 的 `security.Require`。

## 可观测

一个请求的信号来自 `ServerPolicy`：中间件声明这个请求是什么，resilience 发射点据此产出信号。
`rt` 是 `Server` bean 在 `Build` 里拿到的 `*inbound.Runtime` bean；`label` 是治理体系里这个
server 的服务标签，比如 `http-server::9090`。

一次请求产出：

- 一个 server span，名为 `<METHOD> <route>`——中间件挂在 mux 路由内时取匹配到的 `ServeMux`
  pattern，否则取具体 URL path——带 `http.request.method`、`url.path`，退出时再带
  `http.response.status_code` 与 `status`；
- `http.server.request.duration`（Float64Histogram，秒）与 `http.server.active_requests`
  （Int64UpDownCounter），label 为 `http.request.method`、`http.response.status_code` 与 `status`；
- 一行访问日志，tag `_app_http_server_access`（`log.RegisterAppTag("http_server", "access")`），
  带 `http.request.method`、`url.path`、`http.response.status_code`、`status` 与 `duration_ms`。
  5xx 为 Warn 行；span 与该行在 `status` 上一致。

这些命名就是 HTTP 家族的那一套——gin、echo、hertz 用的也是它们——所以应用在 stdlib server 与 gin
之间切换时看板不变。span 与指标走 `starter-otel` 安装的全局 OTel；未引入时它们是 no-op，只写
访问日志。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic/`](examples/basic/) | 一个 server、一个 `Server` bean，路由上挂了中间件套件：一条 bearer 认证路由、一条权限守卫路由、一条 CSRF 守卫的浏览器路由，启动时全部自校验 |

## 生命周期

TLS 配置错误、`Server` 返回错误，都在构造期失败。`Run` 立即绑定监听器——端口冲突在启动期失败——
并在就绪信号之后开始服务。`Stop` 通过 `http.Server.Shutdown` 排空在途请求，所以 server 停止时
监听端口随之释放。

## 需要知道的边界

- **mux 是空的。** `http.NewServeMux()` 不注册路由、不装中间件；server 上的一切都由应用的
  `Server` bean 给出。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
- **`ca-file` 即 mTLS。** 设置后要求并校验客户端证书；普通 TLS 留空即可。
- **超时是 server 级的。** 它们是标准装配拥有的监听器的属性；替换了装配的 server 自己拥有它们。
