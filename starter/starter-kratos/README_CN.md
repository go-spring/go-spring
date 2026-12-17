# starter-kratos

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 kratos 的 transport server。每个子包都是独立 starter，
拥有自己的配置前缀。Kratos 没有运行时配置文件格式：它的原生配置就是 transport
选项加上 `kratos.Option`，因此 starter 只绑定 endpoint 与身份，其余交给原生代码
seam。

| 子包 | 配置前缀 | 原生 server | `*Server` 上的访问器 | 原生 app option |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `s.GRPC()` | `[]kratos.Option` 交给 `NewServer` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `s.HTTP()` | `[]kratos.Option` 交给 `NewServer` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `s.WS()` | `[]kratos.Option` 交给 `NewServer` |

分工是这个 starter 的核心：

- **保留 kratos 的多 server 模型。** 每个 `${spring.kratos-<proto>.<name>}`
  条目都是独立原生 server，有自己的监听、端口和 `kratos.App`。kratos 每进程可跑
  多种 transport，starter 也一样；条目不会被压成一个 server。
- **starter 只绑定 endpoint 与身份。** `addr` 是唯一必填 key；其余只有 `name`、
  `network`、以及 gRPC/HTTP 的 `timeout`。kratos 用代码表达的东西——registry、
  TLS、拦截器、middleware、tracing、metrics——都留在原生代码里。
- **唯一的代码接缝负责装配。** 每个子包注册一个 `DefaultDriver`——对 `Config` 调
  `NewServer`，什么都不挂——应用的 `Driver` bean 在它之上构建并在原生 transport 上挂路由或
  注册服务；条目的 `driver` 键指名它。
- **原生 `kratos.Option` 是 driver 里的普通工作。** registry（`kratos.Registrar`）、metadata 和
  启停 hook——必须在构建 `kratos.App` 时就存在的部分——由 driver 传给 `NewServer(name, c,
  opts...)`。

## 快速开始

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	s, err := StarterKratosHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Route("/").GET("/hello", hello)
	return s, nil
}

func init() {
	gs.Provide(func() StarterKratosHTTP.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.kratos-http.api.addr=127.0.0.1:8000
spring.kratos-http.api.driver=api
```

一个原生 `kratos.Option`，例如 etcd registrar，由 driver 交给 `NewServer`：

```go
func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosGRPC.Config) (*StarterKratosGRPC.Server, error) {
	s, err := StarterKratosGRPC.NewServer(name, c, kratos.Registrar(d.reg))
	if err != nil {
		return nil, err
	}
	pb.RegisterGreeterServer(s.GRPC(), &Greeter{repo: d.repo})
	return s, nil
}
```

## 配置

只有 `addr` 必填。没有 `enabled` 开关：没有任何条目时进程不注册 server。每个族还接受
`spring.kratos-<proto>.default-driver`：没写自己 `driver` 的条目都用的 `Driver` bean。

### `spring.kratos-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `driver` | `spring.kratos-<proto>.default-driver` | `Driver` bean 名；为空表示容器中唯一的那个——应用贡献了自己的之后就是歧义错误 |
| `addr` | —（必填） | gRPC 监听地址 |
| `name` | `kratos-grpc` | kratos app 名 |
| `network` | | 监听网络；留空用 kratos 默认（`tcp`） |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `driver` | `spring.kratos-<proto>.default-driver` | `Driver` bean 名；为空表示容器中唯一的那个——应用贡献了自己的之后就是歧义错误 |
| `addr` | —（必填） | HTTP 监听地址 |
| `name` | `kratos-http` | kratos app 名 |
| `network` | | 监听网络；留空用 kratos 默认（`tcp`） |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `driver` | `spring.kratos-<proto>.default-driver` | `Driver` bean 名；为空表示容器中唯一的那个——应用贡献了自己的之后就是歧义错误 |
| `addr` | —（必填） | WebSocket 监听地址 |
| `name` | `kratos-ws` | kratos app 名 |
| `network` | | 监听网络；留空用传输层默认 |
| `path` | `/` | WebSocket 升级路径 |

WebSocket 帧为对称二进制：`<4 字节小端 uint32 消息类型><JSON payload>`。

## 示例

每个示例都是独立模块，并用真实客户端自断言。除 `naming-etcd` 外都不需要外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`grpc/examples/basic`](grpc/examples/basic/) | 一个 server、注入式 `Driver`，业务失败用 gRPC status code |
| [`grpc/examples/middleware`](grpc/examples/middleware/) | 两个具名 `Driver` 由 `driver` 选择，`s.GRPC().Use` 装原生 middleware，`kratos.Registrar` 交给 `NewServer` |
| [`grpc/examples/stream`](grpc/examples/stream/) | 手写 `grpc.ServiceDesc` 上的 server/client/双向 streaming |
| [`grpc/examples/observability`](grpc/examples/observability/) | 原生 kratos tracing/metrics middleware，从内存 exporter 与 manual metric reader 离线回读 |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | etcd 注册作为 Driver 交给 `NewServer` 的原生 `kratos.Registrar`；自测按名字发现 server（需要 etcd） |
| [`http/examples/basic`](http/examples/basic/) | 一个 server、注入式 `Driver`、原生 kratos 400 |
| [`http/examples/middleware`](http/examples/middleware/) | 两个具名 `Driver`、`s.HTTP().Use` + `ctx.Middleware` 的原生 middleware、交给 `NewServer` 的 registrar |
| [`http/examples/validation`](http/examples/validation/) | 业务代码前的 JSON 校验；非法请求不增加业务计数器 |
| [`http/examples/observability`](http/examples/observability/) | 原生 kratos tracing/metrics middleware，离线回读 |
| [`ws/examples/basic`](ws/examples/basic/) | 一个 WebSocket server、`Driver`、framed 消息 handler |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP 与 gRPC 同进程：一个共享 `Greeter` bean 挂在两个协议后面，真实客户端自断言 |

更宽的 starter 矩阵里有两项有意缺席。**TLS** 是原生 transport 选项
（`kgrpc.TLSConfig`/`khttp.TLSConfig`）：`Config` 不带它，也没有示例展示 driver 自己构建 transport。
**Retry** 在 kratos v2.9.2 没有原生 middleware，手写重试循环教不到框架 seam。两者都是扩展，不是 Go-Spring key。

## 装配 server

每个子包导出同一个接缝：

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

它每个条目调用一次，参数是该条目的名字与 `Config`，返回可直接服务的 server。starter 无条件注册内建的
`DefaultDriver`——对 `Config` 调 `NewServer`，什么都不挂——应用贡献自己的 `Driver` bean，由条目的 `driver`
键选中，或由族级 `default-driver` 写一次选中全部。driver 是 bean，所以路由或服务需要什么它就能注入什么。
路由不同的 server 是另一个 `Driver` bean（`grpc/examples/middleware`），绝不是按传入的 name 分支——
`scripts/check-driver-name.sh` 会拒绝。

middleware 不是 kratos 的 app option。在 driver 里装到原生 transport：`s.GRPC().Use("/*", mw...)`、
`s.HTTP().Use("/*", mw...)`（并在 `ctx.Middleware` 里执行），或在 `s.WS()` 上绑 handler。App 的原生
`kratos.Option` 传给 `NewServer(name, c, opts...)`。

bean 名是 `kratos-grpc.<name>`、`kratos-http.<name>`、`kratos-ws.<name>`：http、grpc、ws 条目可能共用
同一个实例名，裸名会在不同 family 间冲突。

## 生命周期

`NewServer` 构建原生 transport 与 `kratos.App`；Driver 交给它选项并在结果上挂载。`Driver` 返回错误在构造期失败。`Run`
在 readiness 信号后启动 `app.Run()`；kratos 在这里绑定 listener，所以端口冲突在
`Run` 暴露。`Stop` 通知 `Run`，`Run` 用 `app.Stop()` 拆除 App。

## 需要知道的边界

- **transport 是裸的。** recovery、tracing、metrics、访问日志、请求 ID、kratos
  日志桥和治理都不内置；应用自己添加，也就自己承担策略。
- **没有 TLS key。** kratos 把 TLS 表达为原生 transport 选项，而 `Config` 只含 endpoint 与身份、`NewServer`
  接受的是 app 级 `kratos.Option`。需要 TLS 的 driver 用原生包自己构建 transport 再交给自己的
  `kratos.App`；目前没有这样的示例。不是 Go-Spring key。
- **WebSocket 条目需要不同 path。** kratos-transport 把升级 handler 注册在
  进程级默认 `http.ServeMux` 上，所以同进程的两个 WebSocket 条目必须用不同
  `path`；同 path 即使地址不同也会在构造期 panic。
- **端口冲突在 Run 才发现，不在构造期。** `kratos.App` 启动前不探测地址。
- **每个条目一个 `kratos.App`。** 每个条目的 Driver 交给 `NewServer` 自己的选项，所以需要按条目不同的选项就是
  另一个 `Driver` bean。
