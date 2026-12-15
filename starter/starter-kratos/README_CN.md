# starter-kratos

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 kratos 的 transport server。每个子包都是独立 starter，
拥有自己的配置前缀。Kratos 没有运行时配置文件格式：它的原生配置就是 transport
选项加上 `kratos.Option`，因此 starter 只绑定 endpoint 与身份，其余交给原生代码
seam。

| 子包 | 配置前缀 | 原生 server | `RegisterFunc` 访问器 | `OptionsFunc` |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `s.GRPC()` | `[]kratos.Option` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `s.HTTP()` | `[]kratos.Option` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `s.WS()` | `[]kratos.Option` |

分工是这个 starter 的核心：

- **保留 kratos 的多 server 模型。** 每个 `${spring.kratos-<proto>.<name>}`
  条目都是独立原生 server，有自己的监听、端口和 `kratos.App`。kratos 每进程可跑
  多种 transport，starter 也一样；条目不会被压成一个 server。
- **starter 只绑定 endpoint 与身份。** `addr` 是唯一必填 key；其余只有 `name`、
  `network`、以及 gRPC/HTTP 的 `timeout`。kratos 用代码表达的东西——registry、
  TLS、拦截器、middleware、tracing、metrics——都留在原生代码里。
- **注册是必填的。** `RegisterFunc` bean 在原生 transport 上挂路由或注册服务。
  配好的条目缺它会依赖解析失败，而不是静默地什么都不服务。
- **原生 `kratos.Option` 只有一个入口。** `OptionsFunc` 提供 registry
  （`kratos.Registrar`）、metadata 和启停 hook——必须在构建 `kratos.App` 时
  就存在的部分。

## 快速开始

```go
func init() {
	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(name string, s *StarterKratosHTTP.Server) error {
			s.HTTP().Route("/").GET("/hello", hello)
			return nil
		}
	})
}
```

```properties
spring.kratos-http.api.addr=127.0.0.1:8000
```

一个原生 `kratos.Option`，例如 etcd registrar：

```go
gs.Provide(func() StarterKratosGRPC.OptionsFunc {
	return func(c StarterKratosGRPC.Config) ([]kratos.Option, error) {
		return []kratos.Option{kratos.Registrar(reg)}, nil
	}
})
```

## 配置

只有 `addr` 必填。没有 `enabled` 开关：没有任何条目时进程不注册 server；配了条目
就必须有 `RegisterFunc`。

### `spring.kratos-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | `RegisterFunc` bean 名；为空表示容器中唯一的那个 |
| `addr` | —（必填） | gRPC 监听地址 |
| `name` | `kratos-grpc` | kratos app 名 |
| `network` | | 监听网络；留空用 kratos 默认（`tcp`） |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | `RegisterFunc` bean 名；为空表示容器中唯一的那个 |
| `addr` | —（必填） | HTTP 监听地址 |
| `name` | `kratos-http` | kratos app 名 |
| `network` | | 监听网络；留空用 kratos 默认（`tcp`） |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | `RegisterFunc` bean 名；为空表示容器中唯一的那个 |
| `addr` | —（必填） | WebSocket 监听地址 |
| `name` | `kratos-ws` | kratos app 名 |
| `network` | | 监听网络；留空用传输层默认 |
| `path` | `/` | WebSocket 升级路径 |

WebSocket 帧为对称二进制：`<4 字节小端 uint32 消息类型><JSON payload>`。

## 示例

每个示例都是独立模块，并用真实客户端自断言。除 `naming-etcd` 外都不需要外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`grpc/examples/basic`](grpc/examples/basic/) | 一个 server、必填 `RegisterFunc`、注入的 handler bean，业务失败用 gRPC status code |
| [`grpc/examples/middleware`](grpc/examples/middleware/) | 两个具名 `RegisterFunc` 由 `register-func` 选择，`s.GRPC().Use` 装原生 middleware，`OptionsFunc` 提供 `kratos.Registrar` |
| [`grpc/examples/stream`](grpc/examples/stream/) | 手写 `grpc.ServiceDesc` 上的 server/client/双向 streaming |
| [`grpc/examples/observability`](grpc/examples/observability/) | 原生 kratos tracing/metrics middleware，从内存 exporter 与 manual metric reader 离线回读 |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | etcd 注册作为 `OptionsFunc` 提供的原生 `kratos.Registrar`；自测按名字发现 server（需要 etcd） |
| [`http/examples/basic`](http/examples/basic/) | 一个 server、必填 `RegisterFunc`、注入的 handler bean、原生 kratos 400 |
| [`http/examples/middleware`](http/examples/middleware/) | 两个具名 `RegisterFunc`、`s.HTTP().Use` + `ctx.Middleware` 的原生 middleware、`OptionsFunc` 的 registrar |
| [`http/examples/validation`](http/examples/validation/) | 业务代码前的 JSON 校验；非法请求不增加业务计数器 |
| [`http/examples/observability`](http/examples/observability/) | 原生 kratos tracing/metrics middleware，离线回读 |
| [`ws/examples/basic`](ws/examples/basic/) | 一个 WebSocket server、必填 `RegisterFunc`、framed 消息 handler |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP 与 gRPC 同进程：一个共享 `Greeter` bean 挂在两个协议后面，真实客户端自断言 |

更宽的 starter 矩阵里有两项有意缺席。**TLS** 需要原生 transport-option seam
（`kgrpc.TLSConfig`/`khttp.TLSConfig`），当前契约没有暴露：`OptionsFunc` 只是
app 级 `kratos.Option`。**Retry** 在 kratos v2.9.2 没有原生 middleware，手写
重试循环教不到框架 seam。两者都是扩展，不是 Go-Spring key。

## 注册 seam

`RegisterFunc` 必填，每个条目调用一次，拿到活的 `*Server`。它通过访问器在原生
transport 上注册：

```go
gs.Provide(func(repo *Repo) StarterKratosGRPC.RegisterFunc {
	return func(name string, s *StarterKratosGRPC.Server) error {
		pb.RegisterGreeterServer(s.GRPC(), &Greeter{repo: repo})
		return nil
	}
})
```

条目的 `register-func` key 显式选择 bean；为空表示容器中唯一的 `RegisterFunc`
bean。一个 bean 可以服务所有条目，只要按传入的 `name` 派发。bean 名是
`kratos-grpc.<name>`、`kratos-http.<name>`、`kratos-ws.<name>`：http、grpc、
ws 条目可能共用同一个实例名，裸名会在不同 family 间冲突。

middleware 不是 kratos 的 app option。在 `RegisterFunc` 里装到原生 transport：
`s.GRPC().Use("/*", mw...)`、`s.HTTP().Use("/*", mw...)`（并在 `ctx.Middleware`
里执行），或在 `s.WS()` 上绑 handler。

## 生命周期

`newServer` 构建原生 transport、`kratos.App` 与 `OptionsFunc` 选项，然后把活的
server 交给 `RegisterFunc`。`OptionsFunc` 报错或注册失败都在构造期失败。`Run`
在 readiness 信号后启动 `app.Run()`；kratos 在这里绑定 listener，所以端口冲突在
`Run` 暴露。`Stop` 通知 `Run`，`Run` 用 `app.Stop()` 拆除 App。

## 需要知道的边界

- **transport 是裸的。** recovery、tracing、metrics、访问日志、请求 ID、kratos
  日志桥和治理都不内置；应用自己添加，也就自己承担策略。
- **没有 TLS key。** kratos 把 TLS 表达为原生 transport 选项，而 `OptionsFunc`
  是 app 级 `kratos.Option` seam、`Config` 只含 endpoint 与身份。因此目前没有
  配 TLS 的 transport-option seam；加一个属于下一步扩展，而不是加 Go-Spring key。
- **WebSocket 条目需要不同 path。** kratos-transport 把升级 handler 注册在
  进程级默认 `http.ServeMux` 上，所以同进程的两个 WebSocket 条目必须用不同
  `path`；同 path 即使地址不同也会在构造期 panic。
- **端口冲突在 Run 才发现，不在构造期。** `kratos.App` 启动前不探测地址。
- **每个条目一个 `kratos.App`。** 同一个 `OptionsFunc` bean 的选项被该子包所有
  条目共享；需要按条目不同的选项目前无法表达。
