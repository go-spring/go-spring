# starter-echo

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Echo：每个配置条目一个 server。starter 决定有哪些 server、监听在哪里、
怎么超时；应用在每个 server 交给它的引擎上挂自己的路由与中间件。设计说明见包文档
（`go doc go-spring.org/starter-echo`）。

## 快速开始

```go
func init() {
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(name string, s *StarterEcho.Server) error {
			s.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
			return nil
		}
	})
}
```

```properties
spring.echo.api.addr=127.0.0.1:8000
```

## 配置

### `spring.echo.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.echo.<name>.addr` | — (必填) | 监听地址；不配置就没有这个 server |
| `spring.echo.<name>.register-func` | — | 给这个 server 挂路由的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——出现多个时报错 |
| `spring.echo.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.echo.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.echo.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.echo.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.echo.<name>.tls.cert-file` | | 服务端证书 |
| `spring.echo.<name>.tls.key-file` | | 服务端私钥 |
| `spring.echo.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

server bean 名为 `<name>`。

## 注册路由

`RegisterFunc func(name string, s *Server) error` 是唯一的代码接缝，而且是必需的：配置了 server
却没有它，启动失败。它每个条目被调用一次，拿到条目名和活的 `*Server`；`Server.Echo()` 返回的引擎
可变——路由、中间件、引擎级调优都在注册函数里。监听、超时、TLS 留在 `Config` 里，由 starter 拥有。

```go
gs.Provide(func(repo *Repo) StarterEcho.RegisterFunc {
	return func(name string, s *StarterEcho.Server) error {
		s.Echo().GET("/greet", func(c echo.Context) error { return c.String(200, repo.Greet()) })
		return nil
	}
})
```

条目的 `register-func` 键选择 bean；空键表示容器里唯一的 `RegisterFunc` bean。两种形态：

- **一个分发器。** 一个 bean；每个条目都不写 `register-func`，函数按 `name` 分发。
- **每个 server 一个 bean。** N 个具名 bean；每个条目指名自己的那个。

两种形态不能通过空键混用：一旦存在多个 `RegisterFunc` bean，省略 `register-func` 的条目就是歧义
错误。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 一个 server：`RegisterFunc` bean 在 `Server.Echo()` 上挂路由与应用自己的中间件 |
| [`examples/middleware`](examples/middleware/) | 一个 server，挂应用自己写的中间件链——恢复、请求 ID、访问日志、CORS；说明 starter 一个都不内建，包括恢复 |
| [`examples/tls`](examples/tls/) | 双向 TLS 的一个 server，TLS 通过 `spring.echo.tls.tls` 配置；证书启动时生成，不带客户端证书被拒，明文请求到不了路由 |
| [`examples/multi-server-dispatch`](examples/multi-server-dispatch/) | 集中式：两个 server，由一个 `RegisterFunc` 按条目名分发；实例与上例相同，但不写 `register-func` |
| [`examples/multi-server-named-register`](examples/multi-server-named-register/) | 两个 server，各自用 `register-func` 选中具名 `RegisterFunc`（分散式）；选择是显式配置，谁都拿不到对方的路由 |
| [`examples/validation`](examples/validation/) | 绑定与校验都交给框架：带 `json` / `query` tag 的 `c.Bind`，加上应用装到引擎上的校验器，失败时返回指名字段的 400 JSON；starter 自己不做任何校验 |
| [`examples/observability`](examples/observability/) | 在 `spring.observability` 里配置一次 OpenTelemetry：链路传播、span 输出到 stdout、运维端口上的 Prometheus `/metrics`；应用要写的只有引擎上的一个 `otelhttp` 中间件，README 说明了 echo 为什么能挂在引擎上 |
| [`examples/stream`](examples/stream/) | server-sent events 逐事件写入并刷新，发完即结束；说明提供流式服务的实例为什么要调大 `write-timeout`——它约束的是整个响应 |
| [`examples/idl`](examples/idl/) | 用 `idl/greet.idl` 定义 API、经 `gs-http-gen` 提供：生成的绑定、校验与 OpenAPI 文档，框架相关代码只有一个约 40 行的 echo 适配器；`check.sh` 会确认已提交的生成代码是最新的 |

## 生命周期

TLS 配置错误、`RegisterFunc` 返回错误，或配置了 server 却缺少 `RegisterFunc`，都在构造期失败。
`Run` 立即绑定监听器——端口冲突在启动期失败——并在就绪信号之后开始服务。`Stop` 通过
`http.Server.Shutdown` 排空在途请求，所以 server 停止时监听端口随之释放。

## 需要知道的边界

- **引擎是裸的。** 恢复、追踪、指标、请求 ID、CORS、压缩、安全头、健康路由与治理都不内建。在你的
  `RegisterFunc` 里加。
- **超时是 server 级的。** 它们是 starter 拥有的监听器的属性，没有按路由的覆盖。
