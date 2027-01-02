# starter-kratos

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 kratos 的 transport server：每个配置条目一个 server。每个子包都是独立 starter，
拥有自己的配置前缀。starter 决定有哪些 server、监听在哪里、承载哪个 kratos app 名；应用的 `Server` bean
负责装配每个 server，并注册自己的路由或服务。Kratos 没有运行时配置文件格式：它的原生配置就是 transport
选项加上 `kratos.Option`，因此 starter 只绑定 endpoint 与身份，其余交给 `Server` bean。
设计说明见包文档（`go doc go-spring.org/starter-kratos/http`、`.../grpc`、`.../ws`）。

| 子包 | 配置前缀 | 原生 server | `*Instance` 上的字段 | 原生 app option |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `instance.GRPC` | `[]kratos.Option` 交给 `NewInstance` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `instance.HTTP` | `[]kratos.Option` 交给 `NewInstance` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `instance.WS` | `[]kratos.Option` 交给 `NewInstance` |

- **保留 kratos 的多 server 模型。** 每个 `${spring.kratos-<proto>.<name>}` 条目都是独立原生 server，
  有自己的监听、端口和 `kratos.App`。kratos 每进程可跑多种 transport，starter 也一样；条目不会被压成一个
  server。
- **starter 只绑定 endpoint、身份和共享的 `tls` 块。** `addr` 是唯一必填 key；其余只有 `name`、`network`、
  gRPC/HTTP 的 `timeout`、WebSocket 的 `path` 和 `tls.*`。kratos 用代码表达的东西——registry、拦截器、
  middleware、tracing、metrics——都留在 `Server` bean 里的原生代码中。
- **唯一的代码接缝负责装配。** 每个子包导出同一个 `Server` 接口。应用每个条目提供一个 `Server` bean，
  名字就是条目名；bean 调 `NewInstance` 得到标准装配，再在返回的原生 transport 上挂路由或注册服务。

## 快速开始

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKratosHTTP.Config, runtime *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	instance, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.HTTP.Route("/").GET("/hello", hello)
	return instance, nil
}

func init() {
	gs.Provide(func() StarterKratosHTTP.Server { return apiServer{} }).Name("api")
}
```

```properties
spring.kratos-http.api.addr=127.0.0.1:8000
```

一个原生 `kratos.Option`，例如 etcd registrar，由 `Server` bean 交给 `NewInstance`：

```go
func (s *apiServer) Build(ctx context.Context, name string, config StarterKratosGRPC.Config, runtime *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	instance, err := StarterKratosGRPC.NewInstance(config, kratos.Registrar(s.reg))
	if err != nil {
		return nil, err
	}
	pb.RegisterGreeterServer(instance.GRPC, &Greeter{repo: s.repo})
	return instance, nil
}
```

## 配置

只有 `addr` 必填。没有 `enabled` 开关：没有任何条目时进程不注册 server。

### `spring.kratos-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kratos-grpc.<name>.addr` | —（必填） | gRPC 监听地址 |
| `spring.kratos-grpc.<name>.name` | `kratos-grpc` | kratos app 名 |
| `spring.kratos-grpc.<name>.network` | | 监听网络；留空用 kratos 默认（`tcp`） |
| `spring.kratos-grpc.<name>.timeout` | `1s` | transport 单请求超时；`0` 关闭超时 |
| `spring.kratos-grpc.<name>.tls.enabled` | `false` | 以 TLS 提供 gRPC |
| `spring.kratos-grpc.<name>.tls.cert-file` | | 服务端证书 |
| `spring.kratos-grpc.<name>.tls.key-file` | | 服务端私钥 |
| `spring.kratos-grpc.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

### `spring.kratos-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kratos-http.<name>.addr` | —（必填） | HTTP 监听地址 |
| `spring.kratos-http.<name>.name` | `kratos-http` | kratos app 名 |
| `spring.kratos-http.<name>.network` | | 监听网络；留空用 kratos 默认（`tcp`） |
| `spring.kratos-http.<name>.timeout` | `1s` | transport 单请求超时；`0` 关闭超时 |
| `spring.kratos-http.<name>.tls.enabled` | `false` | 以 TLS 提供 HTTP |
| `spring.kratos-http.<name>.tls.cert-file` | | 服务端证书 |
| `spring.kratos-http.<name>.tls.key-file` | | 服务端私钥 |
| `spring.kratos-http.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

### `spring.kratos-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kratos-ws.<name>.addr` | —（必填） | WebSocket 监听地址 |
| `spring.kratos-ws.<name>.name` | `kratos-ws` | kratos app 名 |
| `spring.kratos-ws.<name>.network` | | 监听网络；留空用传输层默认 |
| `spring.kratos-ws.<name>.path` | `/` | WebSocket 升级路径 |
| `spring.kratos-ws.<name>.tls.enabled` | `false` | 以 TLS 提供 WebSocket |
| `spring.kratos-ws.<name>.tls.cert-file` | | 服务端证书 |
| `spring.kratos-ws.<name>.tls.key-file` | | 服务端私钥 |
| `spring.kratos-ws.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

`tls` 块是共享的那一个（`security.TLSConfig`）。`NewInstance` 从 `cert-file`/`key-file` 构建服务端证书对，
交给 transport 自己的 TLS 选项（`kgrpc.TLSConfig`、`khttp.TLSConfig`、`kws.WithTLSConfig`）；`ca-file`
打开双向 TLS。块里的 `tls.server-name` 和 `tls.insecure-skip-verify` 是客户端侧参数，server 绑定后忽略。
默认关闭，不配块时 server 与没有这个块时完全一样。

应用的 `Server` bean 名为 `<name>`，每个 starter 导出的 `gs.Server` 名为 `kratos-grpc.<name>`、
`kratos-http.<name>` 或 `kratos-ws.<name>`：http、grpc、ws 条目可能共用同一个实例名，裸名会在不同 family
间冲突。

WebSocket 帧为对称二进制：`<4 字节小端 uint32 消息类型><JSON payload>`。

## 示例

每个示例都是独立模块，并用真实客户端自断言。除 `naming-etcd` 外都不需要外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`grpc/examples/basic`](grpc/examples/basic/) | 一个 server、一个 `Server` bean，业务失败用 gRPC status code |
| [`grpc/examples/middleware`](grpc/examples/middleware/) | 两个 `Server` bean，`instance.GRPC.Use` 装原生 middleware，`kratos.Registrar` 交给 `NewInstance` |
| [`grpc/examples/stream`](grpc/examples/stream/) | 手写 `grpc.ServiceDesc` 上的 server/client/双向 streaming |
| [`grpc/examples/observability`](grpc/examples/observability/) | 原生 kratos tracing/metrics middleware，从内存 exporter 与 manual metric reader 离线回读 |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | etcd 注册作为 `Server` bean 交给 `NewInstance` 的原生 `kratos.Registrar`；自测按名字发现 server（需要 etcd） |
| [`http/examples/basic`](http/examples/basic/) | 一个 server、一个 `Server` bean、原生 kratos 400 |
| [`http/examples/middleware`](http/examples/middleware/) | 两个 `Server` bean、`instance.HTTP.Use` + `ctx.Middleware` 的原生 middleware、交给 `NewInstance` 的 registrar |
| [`http/examples/validation`](http/examples/validation/) | 业务代码前的 JSON 校验；非法请求不增加业务计数器 |
| [`http/examples/observability`](http/examples/observability/) | 原生 kratos tracing/metrics middleware，离线回读 |
| [`ws/examples/basic`](ws/examples/basic/) | 一个 WebSocket server、一个 `Server` bean、framed 消息 handler |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP 与 gRPC 同进程：一个共享 `Greeter` bean 挂在两个协议后面，真实客户端自断言 |

**TLS** 是每个条目上的 `tls` 块，由 `NewInstance` 交给 transport 自己的 TLS 选项；没有示例展示它，
因为测试已经覆盖（每个子包的 `TestServerStarterTLS`）。更宽的 starter 矩阵里有一项缺席。**Retry** 在
kratos v2.9.2 没有原生 middleware，手写重试循环教不到框架 seam。它是扩展，不是 Go-Spring key。

## 装配 server

每个子包导出同一个接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server；starter 再把它包成条目的
`ServerStarter`，由它负责生命周期。每个条目 `spring.kratos-<proto>.<name>` 必须有且只有一个 `Server` bean，
名字就是 `<name>`；没有就构造失败。没有选择键。内建的 `NewInstance`——原生 transport server 加上承载服务名的
`kratos.App` 的标准装配——不注册成 bean，应用的 `Server` bean 在 `Build` 里调它，再在 `Instance.GRPC`、
`Instance.HTTP` 或 `Instance.WS` 上注册。`Server` 是 bean，所以路由或服务需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在原生 transport server 上挂路由、注册服务或绑 handler。
  快速开始就是这个形态。
- **替换。** 原生 `kratos.Option` 只在构建 `kratos.App` 时存在，所以要 registry、metadata 或启停 hook 的
  `Server` bean 调 `NewInstance(config, opts...)` 把它们传进去，再在结果上注册（`grpc/examples/naming-etcd`）。
  想要不同 transport server 的 `Server` bean 用原生包自己构建，直接返回自己的 `Instance`。

middleware 不是 kratos 的 app option。在原生 transport 上装：`instance.GRPC.Use("/*", mw...)`、
`instance.HTTP.Use("/*", mw...)`（并在 `ctx.Middleware` 里执行），或在 `instance.WS` 上绑 handler。

server 之间的差异放 `Config`；路由不同的 server 就是另一个 `Server` bean（`grpc/examples/middleware`），
绝不是在 `Server` bean 里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 生命周期

`NewInstance` 构建原生 transport 与 `kratos.App`；`Server` bean 交给它选项并在结果上注册。`Server` 返回错误、
或 `tls` 块构建失败，在构造期失败。`Run` 在 readiness 信号后启动 `app.Run()`；kratos 在这里绑定 listener，所以端口冲突在
`Run` 暴露。`Stop` 直接调用 `app.Stop()` 拆除 App，`Run` 随之返回。

## 需要知道的边界

- **transport 是裸的。** recovery、tracing、metrics、访问日志、请求 ID、kratos 日志桥和治理都不内置；应用
  自己添加，也就自己承担策略。
- **TLS 只有 `tls` 块。** kratos 其余原生 transport 选项不是 Go-Spring key：需要的 `Server` bean 用
  `kgrpc.NewServer`/`khttp.NewServer`/`kws.NewServer` 自己构建 transport，并自己加 `TLSConfig` 选项替代这个块。
- **WebSocket 条目需要不同 path。** kratos-transport 把升级 handler 注册在进程级默认 `http.ServeMux` 上，
  所以同进程的两个 WebSocket 条目必须用不同 `path`；同 path 即使地址不同也会在构造期 panic。
- **端口冲突在 Run 才发现，不在构造期。** `kratos.App` 启动前不探测地址。
- **每个条目一个 `kratos.App`。** 每个条目的 `Server` bean 交给 `NewInstance` 自己的选项，所以需要按条目不同的
  选项就是另一个 `Server` bean。
