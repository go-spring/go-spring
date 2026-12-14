# starter-gin

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Gin：每个配置条目一个 `gs.Server`。Go-Spring 决定有哪些 server、监听在哪里、
如何关闭；应用决定每个 server 提供什么——通过一个 `RegisterFunc` bean，在 starter 交给它的引擎上挂
路由与中间件。设计说明见包文档（`go doc go-spring.org/starter-gin`）。

## 快速开始

```go
import StarterGin "go-spring.org/starter-gin"

func init() {
	gs.Provide(func(repo *Repo) StarterGin.RegisterFunc {
		return func(name string, s *StarterGin.Server) error {
			s.Engine().GET("/greet", func(c *gin.Context) { c.JSON(200, repo.Greet()) })
			return nil
		}
	})
}
```

```properties
spring.gin.api.addr=127.0.0.1:8000
```

## 配置

### `spring.gin.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.gin.<name>.addr` | — (必填) | 监听地址 `host:port`；不配置就没有实例 |
| `spring.gin.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.gin.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.gin.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.gin.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.gin.<name>.tls.cert-file` / `key-file` | | 服务端证书与私钥 |
| `spring.gin.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |
| `spring.gin.<name>.register-func` | — | 给本 server 挂路由的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——出现多个时是错误 |

server bean 以条目名 `<name>` 命名。

## 注册路由

`RegisterFunc func(name string, s *Server) error` 是唯一的代码缝，而且是必需的：配置了 server 却没有它时
启动失败，而不是静默不服务。它每个条目被调用一次，拿到条目名和活的 `*Server`，因此路由、中间件与引擎
调优都在注册时经 `Server.Engine()` 完成：

```go
gs.Provide(func(repo *Repo) StarterGin.RegisterFunc {
	return func(name string, s *StarterGin.Server) error {
		s.Engine().GET("/greet", func(c *gin.Context) { c.JSON(200, repo.Greet()) })
		return nil
	}
})
```

条目的 `register-func` 键负责选中 bean；空键表示容器里唯一的那个 `RegisterFunc` bean。两种形态：

- **一个分发器。** 一个 bean；每个条目都不写 `register-func`，函数按 `name` 分支。
- **一个 server 一个 bean。** N 个具名 bean；每个条目指名自己的。

server 较多时推荐第二种，免得单个 `switch` 长成一个看不见的注册表。两种形态不能经空键混用：一旦存在
多个 `RegisterFunc` bean，省略 `register-func` 的条目就是歧义错误。

starter 构造的是裸的 `gin.New()` 引擎：不注册路由、不装中间件，连 recovery 也没有。引擎上的一切都由
应用给出。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 最简单的形态：一个 server、一个 `RegisterFunc` bean、两条路由 |
| [`examples/middleware`](examples/middleware/) | 应用自己的中间件链——recovery、request ID、访问日志与 CORS 全部手写，因为 starter 一个都不自带；展示引擎级与分组级 `Use` 的区别，以及访问日志为什么必须放在 recovery 外面 |
| [`examples/tls`](examples/tls/) | 纯配置实现双向 TLS：条目的 `tls` 块，`ca-file` 要求客户端证书；证书启动时生成，不带证书的客户端被拒绝 |
| [`examples/multi-server-dispatch`](examples/multi-server-dispatch/) | 集中式：两个 server，由一个 `RegisterFunc` 按条目名分发——`api` 挂路由与中间件，`admin` 只挂健康路由；不写 `register-func` |
| [`examples/multi-server-named-register`](examples/multi-server-named-register/) | 逐实例：两个 server，各自用 `register-func` 选中具名 `RegisterFunc`；说明显式选择为什么能避免一个实例误用另一个的路由 |
| [`examples/validation`](examples/validation/) | 绑定与校验都交给框架：`ShouldBindJSON` / `ShouldBindQuery` 加 `binding` tag，失败时返回指名字段的 400 JSON；starter 自己不做任何校验 |
| [`examples/observability`](examples/observability/) | 在 `spring.observability` 里配置一次 OpenTelemetry：链路传播、span 输出到 stdout、运维端口上的 Prometheus `/metrics`；应用要写的只有 `otelhttp` 路由包装，README 说明了 gin 为什么包路由而不是包引擎 |
| [`examples/stream`](examples/stream/) | 用 `c.Stream` 提供 server-sent events：事件产生即刷新，发完即结束；说明提供流式服务的实例为什么要调大 `write-timeout`——它约束的是整个响应 |
| [`examples/idl`](examples/idl/) | 用 `idl/greet.idl` 定义 API、经 `gs-http-gen` 提供：生成的绑定、校验与 OpenAPI 文档，框架相关代码只有一个约 45 行的 gin 适配器；`check.sh` 会确认已提交的生成代码是最新的 |

## 生命周期

TLS 配置错误、`RegisterFunc` 返回错误或端口被占用，都在构造期或 `Run` 绑定监听器时失败——不会拖到第一个
请求。`Run` 立即绑定监听器，在就绪信号之后才 serve；`Stop` 通过 `http.Server.Shutdown` 排空在途请求，
因此监听端口在进程退出前就已释放。

## 需要知道的边界

- **不内建任何策略。** 恢复、追踪、请求 ID、CORS、压缩、安全头、健康路由与治理都属于应用的
  `RegisterFunc`，由它来决定。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
- **`ca-file` 即 mTLS。** 设置后要求并校验客户端证书；普通 TLS 留空即可。
- **引擎只能在 `RegisterFunc` 里改。** 监听、超时与 TLS 由 starter 拥有（`Config`），没有第二个入口。
