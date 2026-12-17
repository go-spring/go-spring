# starter-echo

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Echo：每个配置条目一个 server。starter 决定有哪些 server、监听在哪里、
怎么超时；应用的 `Driver` bean 负责装配每个 server，并挂上自己的路由与中间件。设计说明见包文档
（`go doc go-spring.org/starter-echo`）。

## 快速开始

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	s, err := StarterEcho.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	return s, nil
}

func init() {
	gs.Provide(func() StarterEcho.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.echo.api.addr=127.0.0.1:8000
spring.echo.api.driver=api
```

## 配置

### `spring.echo` —— 族级

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.echo.default-driver` | — | 没写自己 `driver` 的条目都用的 `Driver` bean。在基线里写一次，不用逐条目写 |

### `spring.echo.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.echo.<name>.addr` | — (必填) | 监听地址；不配置就没有这个 server |
| `spring.echo.<name>.driver` | `spring.echo.default-driver` | 装配这个 server 的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——在内建 `DefaultDriver` 是唯一一个时成立，应用贡献了自己的之后就是歧义错误 |
| `spring.echo.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.echo.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.echo.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.echo.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.echo.<name>.tls.cert-file` | | 服务端证书 |
| `spring.echo.<name>.tls.key-file` | | 服务端私钥 |
| `spring.echo.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

server bean 名为 `<name>`。

## 装配 server

`Driver` 是唯一的代码接缝：

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server。starter 无条件注册内建的
`DefaultDriver`——裸引擎、按 `Config` 配好的 `http.Server`、TLS 的标准装配——它不挂任何路由。
应用贡献自己的 `Driver` bean，由条目的 `driver` 键选中。driver 是 bean，所以路由需要什么它就
能注入什么。

两种定制形态：

- **在默认之上加。** 调 `DefaultDriver{}.CreateServer`（或嵌入 `DefaultDriver`），然后在
  `Server.Echo()` 返回的活引擎上挂路由、中间件、引擎级调优。快速开始就是这个形态。
- **替换。** 按自己的方式构建 `Server`——自己的 `echo.Echo`、自己的 `*http.Server`、包一层的
  listener，再用 `NewServer` 包起来。标准装配会做的事就都归你了，包括生命周期契约：`Run` 在就绪信号前绑定，`Stop` 排空。

server 之间的差异放 `Config`；路由不同的 server 就是另一个 `Driver` bean。不要在 driver 里按
`name` 分支——`scripts/check-driver-name.sh` 会拒绝。

有一件事 server 和客户端不一样：落到了内建 `DefaultDriver` 上的条目起得来但没用——它没有路由
（所有路径都 404）。这是可见的，不是静默的；一个 `driver` 为空又没有自己的 driver 的条目得到的就是
它。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 一个 server：`Driver` bean 调默认装配，再在 `Server.Echo()` 上挂路由与应用自己的中间件 |
| [`examples/middleware`](examples/middleware/) | 一个 server，挂应用自己写的中间件链——恢复、请求 ID、访问日志、CORS；说明 starter 一个都不内建，包括恢复 |
| [`examples/tls`](examples/tls/) | 双向 TLS 的一个 server，TLS 通过 `spring.echo.tls.tls` 配置；证书启动时生成，不带客户端证书被拒，明文请求到不了路由 |
| [`examples/multi-server-default-driver`](examples/multi-server-default-driver/) | 两个 server 由同一个 `Driver` bean 装配，`spring.echo.default-driver` 写一次选中；两个条目都不写 `driver` |
| [`examples/multi-server-named-driver`](examples/multi-server-named-driver/) | 两个 server，各自用 `driver` 选中具名 `Driver`；选择是显式配置，谁都拿不到对方的路由 |
| [`examples/validation`](examples/validation/) | 绑定与校验都交给框架：带 `json` / `query` tag 的 `c.Bind`，加上应用装到引擎上的校验器，失败时返回指名字段的 400 JSON；starter 自己不做任何校验 |
| [`examples/observability`](examples/observability/) | 在 `spring.observability` 里配置一次 OpenTelemetry：链路传播、span 输出到 stdout、运维端口上的 Prometheus `/metrics`；应用要写的只有引擎上的一个 `otelhttp` 中间件，README 说明了 echo 为什么能挂在引擎上 |
| [`examples/stream`](examples/stream/) | server-sent events 逐事件写入并刷新，发完即结束；说明提供流式服务的实例为什么要调大 `write-timeout`——它约束的是整个响应 |
| [`examples/idl`](examples/idl/) | 用 `idl/greet.idl` 定义 API、经 `gs-http-gen` 提供：生成的绑定、校验与 OpenAPI 文档，框架相关代码只有一个约 40 行的 echo 适配器；`check.sh` 会确认已提交的生成代码是最新的 |

## 生命周期

TLS 配置错误、`Driver` 返回错误，都在构造期失败。`Run` 立即绑定监听器——端口冲突在启动期失败——
并在就绪信号之后开始服务。`Stop` 通过 `http.Server.Shutdown` 排空在途请求，所以 server 停止时
监听端口随之释放。

## 需要知道的边界

- **引擎是裸的。** 恢复、追踪、指标、请求 ID、CORS、压缩、安全头、健康路由与治理都不内建。在你的
  `Driver` 里加。
- **超时是 server 级的。** 它们是标准装配拥有的监听器的属性，没有按路由的覆盖——替换了装配的
  driver 自己拥有它们。
