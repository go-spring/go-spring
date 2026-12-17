# starter-hertz

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Hertz：每个配置条目一个 server。starter 决定有哪些 server、监听在哪里、
怎么超时；应用的 `Driver` bean 负责装配每个 server，并挂上自己的路由与中间件。设计说明见包文档
（`go doc go-spring.org/starter-hertz`）。

## 快速开始

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	s, err := StarterHertz.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) error { return c.String(http.StatusOK, "pong") })
	return s, nil
}

func init() {
	gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.hertz.api.addr=127.0.0.1:8000
spring.hertz.api.driver=api
```

## 配置

### `spring.hertz` —— 族级

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.hertz.default-driver` | — | 没写自己 `driver` 的条目都用的 `Driver` bean。在基线里写一次，不用逐条目写 |

### `spring.hertz.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.hertz.<name>.addr` | — (必填) | 监听地址；不配置就没有这个 server |
| `spring.hertz.<name>.driver` | `spring.hertz.default-driver` | 装配这个 server 的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——在内建 `DefaultDriver` 是唯一一个时成立，应用贡献了自己的之后就是歧义错误 |
| `spring.hertz.<name>.read-timeout` | `5s` | HTTP 读超时（同时约束读 header） |
| `spring.hertz.<name>.write-timeout` | `5s` | HTTP 写超时 |
| `spring.hertz.<name>.idle-timeout` | `60s` | keep-alive 空闲超时 |
| `spring.hertz.<name>.tls.enabled` | `false` | 提供 HTTPS |
| `spring.hertz.<name>.tls.cert-file` | | 服务端证书 |
| `spring.hertz.<name>.tls.key-file` | | 服务端私钥 |
| `spring.hertz.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

server bean 名为 `<name>`。

starter 构造的是裸引擎：不注册路由、不装中间件，连 recovery 也没有。引擎上的一切都由应用给出。

## 装配 server

`Driver` 是唯一的代码接缝：

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server。starter 无条件注册内建的
`DefaultDriver`——按 `Config` 配好的裸引擎（地址、超时、TLS）的标准装配——它不挂任何路由。
应用贡献自己的 `Driver` bean，由条目的 `driver` 键选中。driver 是 bean，所以路由需要什么它就
能注入什么。

两种定制形态：

- **在默认之上加。** 调 `DefaultDriver{}.CreateServer`（或嵌入 `DefaultDriver`），然后在
  `Server.Hertz()` 返回的活引擎上挂路由、中间件、引擎级调优。快速开始就是这个形态。
- **替换。** 按自己的方式构建 `Server`——自己的 `server.Hertz` 加自选的 `config.Option`、包一层的
  listener，再用 `NewServer` 包起来。标准装配会做的事就都归你了，包括生命周期契约：`Run` 只在就绪信号后服务，`Stop` 排空。

server 之间的差异放 `Config`；路由不同的 server 就是另一个 `Driver` bean。不要在 driver 里按
`name` 分支——`scripts/check-driver-name.sh` 会拒绝。

有一件事 server 和客户端不一样：落到了内建 `DefaultDriver` 上的条目起得来但没用——它没有路由
（所有路径都 404）。这是可见的，不是静默的；一个 `driver` 为空又没有自己的 driver 的条目得到的就是
它。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 最简单的形态：一个 server、一个 `Driver` bean、两条路由 |
| [`examples/middleware`](examples/middleware/) | 应用自己的中间件链——recovery、request ID、访问日志与 CORS 全部手写，因为 starter 一个都不自带；展示引擎级与分组级 `Use` 的区别、访问日志为什么必须放在 recovery 外面，以及引擎自带的 `PanicHandler` 已经覆盖了什么 |
| [`examples/tls`](examples/tls/) | 纯配置实现双向 TLS：条目的 `tls` 块，`ca-file` 要求客户端证书；证书启动时生成，不带证书的客户端被拒绝 |
| [`examples/multi-server-default-driver`](examples/multi-server-default-driver/) | 族级形态：两个 server 由同一个 `Driver` 装配，`spring.hertz.default-driver` 写一次指名；driver 不按 name 分支，所以两个 server 路由相同——`api` 与 `admin` 只有 `addr` 不同；不写 `driver` 键 |
| [`examples/multi-server-named-driver`](examples/multi-server-named-driver/) | 逐 server 形态：两个路由不同的 server，各自由 `driver` 选中的具名 `Driver` 装配；说明显式选择为什么能避免一个实例误用另一个的路由 |
| [`examples/validation`](examples/validation/) | 绑定与校验交给框架：`BindAndValidate` 配 `vd` tag，400 响应体指名字段；starter 自己不校验任何东西 |
| [`examples/observability`](examples/observability/) | 在 `spring.observability` 里配置一次 OpenTelemetry：trace 透传、span 输出到 stdout、Prometheus `/metrics` 挂在 actuator 端口；hertz 不是 net/http 的 server，所以应用要写的是一段直接对着 OTel 全局变量的中间件，产出的 span 和 `http.server.request.duration` 序列与 `otelhttp` 一致 |
| [`examples/stream`](examples/stream/) | 经 `SetBodyStream` 的 server-sent events：事件产生即转发，随后响应结束；说明流式实例为什么要调大 `write-timeout`，它约束的是整个响应 |
| [`examples/idl`](examples/idl/) | 用 `idl/greet.idl` 定义接口、经 `gs-http-gen` 提供服务：生成的绑定、校验与 OpenAPI 文档，通过一个桥接 hertz 请求世界与 handler 的 net/http 世界的适配器挂载，SSE 也能流过；`check.sh` 证明已提交的生成代码是最新的 |

## 生命周期

TLS 配置错误、`Driver` 返回错误，都在构造期失败。`Run` 立即绑定监听器——端口冲突在启动期失败——
并在就绪信号之后开始服务，端口也在那时绑定，不在构造期。`Stop` 通过引擎的 `Shutdown` 排空在途
请求，随后 `Run` 返回 nil。

## 需要知道的边界

- **不内建任何策略。** 恢复、追踪、请求 ID、CORS、压缩、安全头、健康路由与治理都属于应用的
  `Driver`，由它来决定。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
- **端口冲突发现得晚，而且是以 panic 的形式。** 构造期不探测地址；引擎监听失败的地址会从 `Run`
  里 panic 出来，Go-Spring 运行时把它恢复成一次启动失败。
- **超时是引擎级的。** 它们是标准装配构建引擎时的构造选项；自己构建引擎的 driver 自己拥有它们。
