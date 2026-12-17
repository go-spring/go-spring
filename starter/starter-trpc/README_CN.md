# starter-trpc

[English](README.md) | [中文](README_CN.md)

`starter-trpc` 把一个进程的那个 tRPC server 变成 bean，并导出为 `gs.Server`。tRPC 这一侧按 tRPC-Go 自己的方式配置：一份 `trpc_go.yaml`，starter 不翻译其中任何内容——监听、filter、
客户端后端、插件、admin 服务都是这份文件的，和 [tRPC-Go 文档][framework-conf] 写的一字不差。
starter 按 `trpc.NewServer` 的顺序把文件启动起来，Go-Spring 在外面加上生命周期和容器。

starter 不注册任何服务：应用交付一个 `StarterTRPC.Driver` bean，它在 starter 的标准装配之上构建 server 并注册服务——和对 `trpc.NewServer` 的返回值做的是同一批调用。在 `spring.trpc.driver` 里指名这个 bean，就是"这个进程要服务"的声明：

```go
import StarterTRPC "go-spring.org/starter-trpc"

type apiDriver struct{ repo *Repo }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	s, err := StarterTRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{repo: d.repo})
	return s, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterTRPC.Driver { return &apiDriver{repo} }).Name("api")
}
```

```properties
spring.trpc.conf=trpc_go.yaml
spring.trpc.driver=api
```

```yaml
# trpc_go.yaml —— 框架配置文件，按上游的定义写
server:
  filter:
    - recovery
  service:
    - name: trpc.helloworld.greet.GreetService
      ip: 127.0.0.1
      port: 8000
  admin:
    ip: 127.0.0.1
    port: 11014
client:
  service:
    - callee: trpc.helloworld.greet.GreetService
      target: ip://127.0.0.1:8000
      timeout: 1000
```

有了这份文件，生成的客户端桩调用时不传任何 option——`pb.NewGreetServiceClientProxy()` 按 callee
名找到地址和超时；接入一个生态 filter 只要两行：import 它，在 `filter` 里写上名字。

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.trpc.conf` | `trpc_go.yaml` | 框架配置文件 `trpc_go.yaml` 的路径。其余一切都配置在这个文件里，用 tRPC-Go 自己的键 |
| `spring.trpc.driver` | — | 装配 server 的 `Driver` bean 名。设置它就是这个进程成为 server 的声明；空表示容器里唯一的那个 `Driver` bean，应用贡献了自己的之后就是歧义错误 |

只有应用设置了 `spring.trpc.driver` 才会创建 server；starter 自己不启动任何东西。

## starter 对这份文件做了什么

`NewServer` 执行 `trpc.NewServer` 的启动顺序：加载文件、发布为全局 `Config`、初始化插件
（`plugins:`）、注册客户端后端（`client:`）、按容器规格设置 `GOMAXPROCS`、带上文件点名的 filter
构建 server。option 覆盖文件，和上游一致。server 关闭时插件随之关闭。

它与 `trpc.NewServer` 的区别只在失败方式：文件加载不了、点了名却没有 import 的插件或 filter，
都作为构造错误返回；上游是 panic。

## 装配 server

`Driver` 是唯一的代码接缝——和 server 一样，一个进程一个：

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

starter 无条件注册内建的 `DefaultDriver`——对配置的文件调 `NewServer`，不注册服务——应用贡献自己的 `Driver` bean；
driver 是 bean，所以服务需要什么它就能注入什么。它返回错误会让 server 构造失败。

用于覆盖文件的 server option（`WithMaxRoutines`、`WithTLS` 等）在这里没有配置键：需要它们的 driver 自己调
`NewServer(c, opts...)`，再在结果上注册服务。原生 server 是内嵌的，注册和对 `trpc.NewServer` 的返回值做的是同一个调用。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`example-basic`](example-basic/) | 基础：框架文件、filter、插件、链路透传、超时、admin、业务错误码、异步处理 |
| [`example-tls`](example-tls/) | TLS 与双向 TLS：服务端、客户端条目各自携带证书对与 CA |
| [`example-validation`](example-validation/) | 由 `validate` 注解声明、`validation` filter 执行的请求参数校验 |
| [`example-retry`](example-retry/) | `slime` 插件的重试与对冲：按错误码重试，第一次响应前就发起第二次尝试 |
| [`example-stream`](example-stream/) | 服务端流、客户端流、双向流，以及两端的流式 filter |
| [`example-restful`](example-restful/) | 一套 protobuf 服务同时提供 tRPC 协议、泛 HTTP RPC 和 RESTful，外加标准 HTTP 处理器 |
| [`example-tracing`](example-tracing/) | 用 OpenTelemetry filter 做链路追踪，经 OTLP 导出到 Jaeger |
| [`example-observability`](example-observability/) | Prometheus 格式的调用指标、业务计数器、rpcz 和 debuglog filter |
| [`example-naming-consul`](example-naming-consul/) | 两个实例注册到 Consul，按服务名调用并负载均衡；停止时反注册 |
| [`example-naming-polaris`](example-naming-polaris/) | 北极星做名字服务：加权负载均衡与熔断，跑在一份 fork 过的 Polaris Go SDK 上 |

每个都是独立的模块，有自己的 `trpc_go.yaml`、`check.sh` 和按教程写的 README。

## 生命周期

`Run` 在收到就绪信号后于 goroutine 中调用 `Serve` 并等待 server 退出；`Stop` 用 `server.Close(nil)`
关闭 server，这会执行关停钩子（插件的 `Close`）、解除 `Serve` 阻塞并让 `Run` 返回。

## 只调用不提供服务的进程

定时任务、一次性工具或测试，只调用 tRPC 服务而不提供，同样需要框架文件被加载——插件初始化、客户端后端注册。
它交付 `StarterTRPC.SetupFunc` 而不指名 driver，starter 加载文件后调用它：

```go
ready := make(chan struct{})
gs.Provide(func() StarterTRPC.SetupFunc {
	return func() error {
		close(ready) // 名字服务插件和客户端后端此刻已就绪
		return nil
	}
})
```

两者不会同时生效：设置了 `spring.trpc.driver` 的进程，server 已经替它加载了文件，不会再创建 framework bean。

## 需要知道的边界

- **一个进程一份文件。** tRPC-Go 每个进程只有一份全局 `Config`，starter 与之一致：一个进程一个 server。
  要提供多个 tRPC 服务时，把它们列在这份文件的 `server.service` 下。
- **不支持热重启。** `SIGUSR2` 会让 `Serve` fork 出新进程，这和 Go-Spring 容器不在一个模型里；别发这个信号。
- **两套日志。** tRPC-Go 自己的 logger（生态 filter 都经由它输出）和 Go-Spring 的是两套，控制台上会同时出现。

[framework-conf]: https://github.com/trpc-group/trpc-go/blob/main/docs/user_guide/framework_conf.zh_CN.md
