# starter-hertz

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Hertz：每个配置条目一个 `gs.Server`。Go-Spring 决定有哪些 server、监听在哪里、
如何关闭；应用决定每个 server 提供什么——通过一个 `RegisterFunc` bean，在 starter 交给它的引擎上挂
路由与中间件。设计说明见包文档（`go doc go-spring.org/starter-hertz`）。

## 快速开始

```go
import StarterHertz "go-spring.org/starter-hertz"

func init() {
	gs.Provide(func(repo *Repo) StarterHertz.RegisterFunc {
		return func(name string, s *StarterHertz.Server) error {
			s.Hertz().GET("/greet", func(_ context.Context, c *app.RequestContext) { c.JSON(200, repo.Greet()) })
			return nil
		}
	})
}
```

```properties
spring.hertz.api.addr=127.0.0.1:8000
```

## 配置

### `spring.hertz.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.hertz.<name>.addr` | — (必填) | 监听地址 `host:port`；不配置就没有实例 |
| `spring.hertz.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.hertz.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.hertz.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.hertz.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.hertz.<name>.tls.cert-file` / `key-file` | | 服务端证书与私钥 |
| `spring.hertz.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |
| `spring.hertz.<name>.register-func` | — | 给本 server 挂路由的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——出现多个时是错误 |

server bean 以条目名 `<name>` 命名。

## 注册路由

`RegisterFunc func(name string, s *Server) error` 是唯一的代码缝，而且是必需的：配置了 server 却没有它时
启动失败，而不是静默不服务。它每个条目被调用一次，拿到条目名和活的 `*Server`，因此路由、中间件与引擎
调优都在注册时经 `Server.Hertz()` 完成：

```go
gs.Provide(func(repo *Repo) StarterHertz.RegisterFunc {
	return func(name string, s *StarterHertz.Server) error {
		s.Hertz().GET("/greet", func(_ context.Context, c *app.RequestContext) { c.JSON(200, repo.Greet()) })
		return nil
	}
})
```

条目的 `register-func` 键负责选中 bean；空键表示容器里唯一的那个 `RegisterFunc` bean。两种形态：

- **一个分发器。** 一个 bean；每个条目都不写 `register-func`，函数按 `name` 分支。
- **一个 server 一个 bean。** N 个具名 bean；每个条目指名自己的。

server 较多时推荐第二种，免得单个 `switch` 长成一个看不见的注册表。两种形态不能经空键混用：一旦存在
多个 `RegisterFunc` bean，省略 `register-func` 的条目就是歧义错误。

starter 用 hertz 的 `server.New` 构造引擎：不注册路由、不装中间件，连 recovery 也没有。引擎上的一切
都由应用给出。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 最简单的形态：一个 server、一个 `RegisterFunc` bean、两条路由 |
| [`examples/middleware`](examples/middleware/) | 应用自己的中间件链——recovery、request ID、访问日志与 CORS 全部手写，因为 starter 一个都不自带；展示引擎级与分组级 `Use` 的区别、访问日志为什么必须放在 recovery 外面，以及引擎自带的 `PanicHandler` 已经覆盖了什么 |
| [`examples/tls`](examples/tls/) | 纯配置实现双向 TLS：条目的 `tls` 块，`ca-file` 要求客户端证书；证书启动时生成，不带证书的客户端被拒绝 |
| [`examples/multi-server-dispatch`](examples/multi-server-dispatch/) | 集中式：两个 server，由一个 `RegisterFunc` 按条目名分发——`api` 挂路由与中间件，`admin` 只挂健康路由；不写 `register-func` |
| [`examples/multi-server-named-register`](examples/multi-server-named-register/) | 逐实例：两个 server，各自用 `register-func` 选中具名 `RegisterFunc`；说明显式选择为什么能避免一个实例误用另一个的路由 |
| [`examples/validation`](examples/validation/) | 绑定与校验交给框架：`BindAndValidate` 配 `vd` tag，400 响应体指名字段；starter 自己不校验任何东西 |
| [`examples/observability`](examples/observability/) | 在 `spring.observability` 里配置一次 OpenTelemetry：trace 透传、span 输出到 stdout、Prometheus `/metrics` 挂在 actuator 端口；hertz 不是 net/http 的 server，所以应用要写的是一段直接对着 OTel 全局变量的中间件，产出的 span 和 `http.server.request.duration` 序列与 `otelhttp` 一致 |
| [`examples/stream`](examples/stream/) | 经 `SetBodyStream` 的 server-sent events：事件产生即转发，随后响应结束；说明流式实例为什么要调大 `write-timeout`，它约束的是整个响应 |
| [`examples/idl`](examples/idl/) | 用 `idl/greet.idl` 定义接口、经 `gs-http-gen` 提供服务：生成的绑定、校验与 OpenAPI 文档，通过一个桥接 hertz 请求世界与 handler 的 net/http 世界的适配器挂载，SSE 也能流过；`check.sh` 证明已提交的生成代码是最新的 |

## 生命周期

TLS 配置错误或 `RegisterFunc` 返回错误，都在构造期失败——不会拖到第一个请求。`Run` 在就绪信号之后才启动
引擎，端口也在那时才绑定，不在构造期。`Stop` 通过引擎的 `Shutdown` 排空在途请求，随后 `Run` 返回 nil。

## 需要知道的边界

- **不内建任何策略。** 恢复、追踪、请求 ID、CORS、压缩、安全头、健康路由与治理都属于应用的
  `RegisterFunc`，由它来决定。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
- **端口冲突发现得晚，而且是以 panic 的形式。** 构造期不探测地址；引擎监听失败时会从 `Run` 里 panic，
  Go-Spring 的运行时会接住它并关停应用。效果是启动失败，但 `Run` 自己不会返回这个错误。
- **`ca-file` 即 mTLS。** 设置后要求并校验客户端证书；普通 TLS 留空即可。
- **引擎只能在 `RegisterFunc` 里改。** 监听、超时与 TLS 由 starter 拥有（`Config`），没有第二个入口。
