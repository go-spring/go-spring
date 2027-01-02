# starter-thrift/server

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Thrift：每个配置条目一个 server。starter 决定有哪些 server、监听在哪里、
线上怎么编码；应用的 `Server` bean 负责装配每个 server，并绑定自己的 processor。设计说明见包文档
（`go doc go-spring.org/starter-thrift/server`）。

## 快速开始

```go
type apiServer struct{ svc *EchoService }

func (s *apiServer) Build(ctx context.Context, name string, config StarterThriftServer.Config, runtime *inbound.Runtime) (*StarterThriftServer.Instance, error) {
	instance, err := StarterThriftServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.Processor = proto.NewEchoServiceProcessor(s.svc)
	return instance, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterThriftServer.Server { return &apiServer{svc} }).Name("api")
}
```

```properties
spring.thrift.api.addr=:9292
```

## 配置

### `spring.thrift.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.thrift.<name>.addr` | — (必填) | 监听地址；不配置就没有这个 server |
| `spring.thrift.<name>.client-timeout` | `0` | 每连接的客户端 socket 超时（`0` 表示不超时） |
| `spring.thrift.<name>.protocol` | `binary` | 线协议：`binary` / `compact` / `json` / `header` |
| `spring.thrift.<name>.transport` | `none` | 传输层包装：`none`（裸 socket）/ `buffered` / `framed`；`protocol=header` 不能配 `framed`，绑定期报错 |
| `spring.thrift.<name>.buffer-size` | `4096` | `buffered` 的缓冲大小、`framed` 的最大帧大小 |
| `spring.thrift.<name>.tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `spring.thrift.<name>.tls.cert-file` | | 服务端证书 |
| `spring.thrift.<name>.tls.key-file` | | 服务端私钥 |
| `spring.thrift.<name>.tls.ca-file` | | 受信客户端 CA；设置后要求客户端证书（mTLS） |

server bean 名为 `<name>`。

协议和传输层必须与客户端一致，不一致会破坏线上数据。

## 装配 server

`Server` 是唯一的代码接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server；starter 再把它包成条目的
`ServerStarter`，由它负责生命周期。每个条目 `spring.thrift.<name>` 必须有且只有一个 `Server` bean，
名字就是 `<name>`；没有就构造失败。没有选择键。内建的 `NewInstance`——校验过协议名和传输名的
`Config`——不注册成 bean，应用的 `Server` bean 在 `Build` 里调它，再在返回的实例上绑定 processor。
`Server` 是 bean，所以 processor 需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后把 `Instance.Processor` 设成你的 processor，或者设成套在
  生成 processor 外面的装饰器。快速开始就是这个形态。
- **替换。** 按自己的方式构建 `Instance`——`&Instance{Config: config, Processor: proc}`——从
  `Server` bean 里直接返回它。TSimpleServer 所依据的 `Config` 就归你了；生命周期仍由 starter 负责
  （`Run` 在就绪信号之前监听，`Stop` 中断）。

server 之间的差异放 `Config`；processor 不同的 server 就是另一个 `Server` bean。不要在 `Server` bean
里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic/`](examples/basic/) | 最简单的形态：一个 server、一个 `Server` bean，生成的 `EchoService` processor 外面套一层日志装饰器；compact 协议加 framed 传输，客户端保持一致 |

## 生命周期

未知的 protocol 或 transport、`Server` 返回错误、没有 processor 的实例、TLS 配置错误，都在构造期失败。
`Run` 先监听再等就绪信号——端口冲突在那里失败——信号到了才开始服务，
一直运行到 `Stop` 中断 accept 循环、等在途连接结束。

## 需要知道的边界

- **不内建任何策略。** processor 中间件、追踪、指标、访问日志与治理都属于应用的 `Server`，由它来决定。
- **线上设置是与客户端的约定。** 协议和传输层必须一致，不一致会破坏线上数据。
- **TLS 配置在构造期读取。** `cert-file` 和 `key-file` 是服务端证书对；
  `ca-file` 即 mTLS，要求并校验客户端证书。
- **同一进程里的多个 server starter 不能共用端口。** 地址由应用分配，互不冲突。
