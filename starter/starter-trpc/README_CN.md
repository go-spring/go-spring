# starter-trpc

[English](README.md) | [中文](README_CN.md)

把一个进程的那个 tRPC server 变成 bean，并导出为 `gs.Server`。tRPC 这一侧按 tRPC-Go 自己的方式配置：一份 `trpc_go.yaml`，starter 不翻译其中任何内容——监听、filter、
客户端后端、插件、admin 服务都是这份文件的，和 [tRPC-Go 文档][framework-conf] 写的一字不差。
starter 按 `trpc.NewServer` 的顺序把文件启动起来，Go-Spring 在外面加上生命周期和容器。设计说明见包文档
（`go doc go-spring.org/starter-trpc`）。

## 快速开始

```go
type apiServer struct{ repo *Repo }

func (s *apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	instance, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServiceService(instance, &GreetServiceImpl{repo: s.repo})
	return instance, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterTRPC.Server { return &apiServer{repo} }).Name("trpc")
}
```

```properties
spring.trpc.conf=trpc_go.yaml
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

server bean 名为 `trpc`。只有应用提供同名 `Server` bean 时它才存在；starter 自己不启动任何东西。

## 装配 server

`Server` 是唯一的代码接缝——和 server 一样，一个进程一个：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它被调用一次，拿到 family 名和 `Config`，返回可直接服务的 server；starter 再把它包成 `ServerStarter`
bean `trpc`，由它负责生命周期。它返回错误会让 server 构造失败。`Server` 是 bean 类型，所以服务需要
什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在 `Instance` 内嵌的 `*server.Server` 上注册服务。
  快速开始就是这个形态。
- **替换。** 用于覆盖文件的 server option（`WithMaxRoutines`、`WithTLS` 等）没有配置键：需要它们的
  `Server` bean 自己调 `NewInstance(c, opts...)`，再在结果上注册服务。

不要在 `Server` bean 里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic/wiring_test.go`](examples/basic/wiring_test.go/) | 基础：框架文件、filter、插件、链路透传、超时、admin、业务错误码、异步处理 |
| [`examples/tls/wiring_test.go`](examples/tls/wiring_test.go/) | TLS 与双向 TLS：服务端、客户端条目各自携带证书对与 CA |
| [`examples/validation/wiring_test.go`](examples/validation/wiring_test.go/) | 由 `validate` 注解声明、`validation` filter 执行的请求参数校验 |
| [`examples/retry/wiring_test.go`](examples/retry/wiring_test.go/) | `slime` 插件的重试与对冲：按错误码重试，第一次响应前就发起第二次尝试 |
| [`examples/stream/wiring_test.go`](examples/stream/wiring_test.go/) | 服务端流、客户端流、双向流，以及两端的流式 filter |
| [`examples/restful/wiring_test.go`](examples/restful/wiring_test.go/) | 一套 protobuf 服务同时提供 tRPC 协议、泛 HTTP RPC 和 RESTful，外加标准 HTTP 处理器 |
| [`examples/tracing/wiring_test.go`](examples/tracing/wiring_test.go/) | 用 OpenTelemetry filter 做链路追踪，经 OTLP 导出到 Jaeger |
| [`examples/observability/wiring_test.go`](examples/observability/wiring_test.go/) | Prometheus 格式的调用指标、业务计数器、rpcz 和 debuglog filter |
| [`examples/naming-consul/wiring_test.go`](examples/naming-consul/wiring_test.go/) | 两个实例注册到 Consul，按服务名调用并负载均衡；停止时反注册 |
| [`examples/naming-polaris/provider/trpc_go.yaml`](examples/naming-polaris/provider/trpc_go.yaml/) | 北极星做名字服务：加权负载均衡与熔断，跑在一份 fork 过的 Polaris Go SDK 上 |

每个都是独立的模块，有自己的 `trpc_go.yaml`、`check.sh` 和按教程写的 README。

## 生命周期

文件加载不了、点了名却没有 import 的插件或 filter、`Server` 返回错误，都在构造期失败。`Run` 在收到
就绪信号后于 goroutine 中调用 `Serve` 并等待 server 退出；`Stop` 用 `server.Close(nil)`
关闭 server，这会执行关停钩子（插件的 `Close`）、解除 `Serve` 阻塞并让 `Run` 返回。

## 只调用不提供服务的进程

定时任务、一次性工具或测试，只调用 tRPC 服务而不提供，同样需要框架文件被加载——插件初始化、客户端后端注册。
它交付 `StarterTRPC.SetupFunc` 而不提供 `Server` bean，starter 加载文件后调用它：

```go
ready := make(chan struct{})
gs.Provide(func() StarterTRPC.SetupFunc {
	return func() error {
		close(ready) // 名字服务插件和客户端后端此刻已就绪
		return nil
	}
})
```

两者不会同时生效：有 `Server` bean 的进程，server 已经替它加载了文件，不会再创建 framework bean。

## 需要知道的边界

- **一个进程一份文件。** tRPC-Go 每个进程只有一份全局 `Config`，starter 与之一致：一个进程一个 server。
  要提供多个 tRPC 服务时，把它们列在这份文件的 `server.service` 下。
- **不支持热重启。** `SIGUSR2` 会让 `Serve` fork 出新进程，这和 Go-Spring 容器不在一个模型里；别发这个信号。
- **两套日志。** tRPC-Go 自己的 logger（生态 filter 都经由它输出）和 Go-Spring 的是两套，控制台上会同时出现。

[framework-conf]: https://github.com/trpc-group/trpc-go/blob/main/docs/user_guide/framework_conf.zh_CN.md
