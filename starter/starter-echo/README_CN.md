# starter-echo

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Echo：每个配置条目一个 server。starter 决定有哪些 server、监听在哪里、
怎么超时；应用的 `Server` bean 负责装配每个 server，并挂上自己的路由与中间件。设计说明见包文档
（`go doc go-spring.org/starter-echo`）。

## 快速开始

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	instance, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.Echo.GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	return instance, nil
}

func init() {
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}
```

```properties
spring.echo.api.addr=127.0.0.1:8000
```

## 配置

### `spring.echo.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.echo.<name>.addr` | — (必填) | 监听地址；写了条目但 addr 为空在绑定期报错（`expr:"$ != ''"`） |
| `spring.echo.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.echo.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.echo.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.echo.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.echo.<name>.tls.cert-file` | | 服务端证书 |
| `spring.echo.<name>.tls.key-file` | | 服务端私钥 |
| `spring.echo.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

server bean 名为 `<name>`。

starter 构造的是裸的 `echo.New()` 引擎：不注册路由、不装中间件，连 recovery 也没有。引擎上的一切都由
应用给出。

## 装配 server

`Server` 是唯一的代码接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server；starter 再把它包成条目的
`ServerStarter`，由它负责生命周期。每个条目 `spring.echo.<name>` 必须有且只有一个 `Server` bean，
名字就是 `<name>`；没有就构造失败。没有选择键。内建的 `NewInstance`——裸引擎、按 `Config` 配好的
`http.Server`、TLS 的标准装配——不注册成 bean，应用的 `Server` bean 在 `Build` 里调它，
再在返回的引擎上挂路由。`Server` 是 bean，所以路由需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在 `Instance.Echo` 上挂路由、中间件、引擎级调优。
  快速开始就是这个形态。
- **替换。** 按自己的方式构建 `Instance`——自己的 `echo.Echo`、自己的 `*http.Server`、包一层的
  listener——从 `Server` bean 里直接返回它。标准装配会做的事就都归你了；生命周期仍由 starter 负责（`Run` 在就绪信号前绑定，`Stop` 排空）。

server 之间的差异放 `Config`；路由不同的 server 就是另一个 `Server` bean。不要在 `Server` bean
里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 最简单的形态：一个 server、一个 `Server` bean、两条路由 |
| [`examples/middleware`](examples/middleware/) | 应用自己的中间件链——recovery、request ID、访问日志与 CORS 全部手写，因为 starter 一个都不自带 |
| [`examples/tls`](examples/tls/) | 纯配置实现双向 TLS：条目的 `tls` 块，`ca-file` 要求客户端证书；证书启动时生成，不带证书的客户端被拒绝 |
| [`examples/multi-server-shared-routes`](examples/multi-server-shared-routes/) | 两个路由相同的 server：同一个 server 类型注册到两个条目名下，因为 bean 必须与条目同名；`api` 与 `admin` 只有 `addr` 不同 |
| [`examples/multi-server-different-routes`](examples/multi-server-different-routes/) | 两个路由不同的 server，各自由与自己同名的 server bean 装配；一个 bean 只服务于与它同名的条目 |
| [`examples/validation`](examples/validation/) | 绑定与校验都交给框架：带 `json` / `query` tag 的 `c.Bind`，加上应用装到引擎上的校验器，失败时返回指名字段的 400 JSON；starter 自己不做任何校验 |
| [`examples/observability`](examples/observability/) | 在 `spring.observability` 里配置一次 OpenTelemetry：链路传播、span 输出到 stdout、运维端口上的 Prometheus `/metrics`；应用的 HTTP 插桩挂在引擎上：自定义 span 名、`otelhttp` 中间件与 `traceparent` 响应头（见示例 main.go） |
| [`examples/stream`](examples/stream/) | server-sent events 逐事件写入并刷新，发完即结束；说明提供流式服务的实例为什么要调大 `write-timeout`——它约束的是整个响应 |
| [`examples/idl`](examples/idl/) | 用 `idl/greet.idl` 定义 API、经 `gs-http-gen` 提供：生成的绑定、校验与 OpenAPI 文档，框架相关代码只有 `starter-echo/router` 的一次 `router.Mount` 调用；`check.sh` 会确认已提交的生成代码是最新的 |

## 生命周期

TLS 配置错误、`Server` 返回错误，都在构造期失败。`Run` 立即绑定监听器——端口冲突在启动期失败——
并在就绪信号之后开始服务。`Stop` 通过 `http.Server.Shutdown` 排空在途请求，所以 server 停止时
监听端口随之释放。

## 需要知道的边界

- **不内建任何策略。** 恢复、追踪、请求 ID、CORS、压缩、安全头、健康路由与治理都属于应用的
  `Server`，由它来决定；`echo.New()` 是裸引擎，应用不挂就既不记日志也不做 recovery。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
- **`ca-file` 即 mTLS。** 设置后要求并校验客户端证书；普通 TLS 留空即可。
- **超时是 server 级的。** 它们是标准装配拥有的监听器的属性；替换了装配的 server 自己拥有它们。
