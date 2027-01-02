# starter-go-zero

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 go-zero 的两类 server。每个子包都是独立 starter，拥有自己的配置前缀；
每个 family 每进程只有一个 server，所以两套 key 都没有实例名。starter 决定 server 存在、监听在哪里、
加载哪个原生配置文件；应用的 `Server` bean 负责装配 server，挂路由或注册服务。设计说明见包文档
（`go doc go-spring.org/starter-go-zero/rest`、`go doc go-spring.org/starter-go-zero/zrpc`）。

| 子包 | 配置前缀 | 原生 server | 配置方式 | `Server` bean 挂什么 |
| --- | --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest` | `rest.Server`（HTTP、WebSocket） | 原生 `rest.RestConf` 文件 | 路由、中间件、`rest.RunOption` |
| `zrpc` | `spring.go-zero-zrpc` | `zrpc.RpcServer`（gRPC） | 原生 `zrpc.RpcServerConf` 文件 | 服务、`grpc.ServerOption` |

分工是这样的：

- **原生配置归原生。** `rest.RestConf` / `zrpc.RpcServerConf` 由 go-zero 自己的
  `conf.Load` 从 `config-file` 加载。超时、请求体/连接上限、health、etcd 注册、
  内置中间件开关、tracing/metrics agent 都用 go-zero 的 key 配置，不再镜像成一套
  Go-Spring key。TLS 两半不同：`rest.RestConf` 自带它（`CertFile`/`KeyFile`），所以
  rest 沿用 go-zero 的 key；`zrpc.RpcServerConf` 没有 TLS 字段——go-zero 在代码里以
  `grpc.ServerOption` 传入——所以 zrpc 绑定共享的 `tls.*` 块，由 `NewInstance` 把它变成
  那个 option。
- **starter 只绑定 endpoint。** `addr` 必填，并始终覆盖文件里的
  `Host`/`Port`（rest）或 `ListenOn`（zrpc）；`name` 可以覆盖文件里的服务名。
- **一个 `Server` bean 负责装配。** 它挂路由（rest）或注册服务（zrpc），并携带原生代码选项，
  也就是 go-zero 只能用代码表达、配置文件表达不了的那部分：`rest.RunOption`
  （自定义 404、CORS、文件路由）和 `grpc.ServerOption`（拦截器、消息大小限制）。

## 快速开始

两个 server 同进程运行时，它们共用的进程级 `service.ServiceConf`（`Mode`、`Log`、
`Telemetry`、`DevServer`、`Shutdown`、`Profiling`）只从 `spring.go-zero.config-file`
加载一次。要用它的 `Server` bean 把它当可选 bean 注入，再交给 `NewInstance`；各协议文件
只保留自己的字段和 `Name`。参见 [`examples/rest-zrpc`](examples/rest-zrpc/)。

rest：

```go
import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

type apiServer struct{ ctrl *Controller }

func (s *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(instance.REST, s.ctrl)
	return instance, nil
}

func init() {
	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.Server { return &apiServer{ctrl} }).Name("go-zero-rest")
}
```

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=etc/api.yaml
```

zrpc：

```go
import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

type apiServer struct{ provider *GreetProvider }

func (s *apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	// zrpc 在 server 启动时才构建 *grpc.Server，所以注册是交给 NewInstance 的 ServiceRegistrar。
	return StarterGoZeroZRPC.NewInstance(config, nil, func(_ string, grpcSvr *grpc.Server) error {
		return greet.RegisterGreetServer(grpcSvr, s.provider)
	})
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.Server { return &apiServer{provider} }).Name("go-zero-zrpc")
}
```

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=etc/greet.yaml
```

`conf.Load` 会应用 go-zero 的 `json:"default=..."` 默认值，因此原生文件的行为
与普通 go-zero 服务完全一致。也正因如此，文件必须是完整的原生配置：rest 需要
`Name`、`Host`、`Port`，zrpc 需要 `Name`、`ListenOn`；starter 的 `addr`
随后覆盖 endpoint。没有文件时，go-zero 的默认值照常生效。

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero.config-file` | — | 进程内所有 go-zero server 共用的原生 `ServiceConf` 文件，由 `conf.Load` 加载，以 `*service.ServiceConf` bean 提供 |
| `spring.go-zero-rest.addr` | —（必填） | 监听 `host:port`；host 为空表示 `0.0.0.0` |
| `spring.go-zero-rest.name` | 文件值，否则 `go-zero` | 原生服务名 |
| `spring.go-zero-rest.config-file` | — | 原生 go-zero 配置（`.yaml`、`.yml`、`.json`、`.json5`、`.toml`），由 `conf.Load` 加载 |
| `spring.go-zero-zrpc.addr` | —（必填） | gRPC 监听地址 |
| `spring.go-zero-zrpc.name` | 文件值，否则 `go-zero` | 原生服务名 |
| `spring.go-zero-zrpc.config-file` | — | 原生 go-zero 配置，由 `conf.Load` 加载 |
| `spring.go-zero-zrpc.tls.enabled` | `false` | 以 TLS 提供 gRPC：`NewInstance` 在原生 option 之前加上由块构建的 `grpc.Creds` option；关闭时 server 为明文 |
| `spring.go-zero-zrpc.tls.cert-file` / `spring.go-zero-zrpc.tls.key-file` | —（`tls.enabled` 时必填） | server 密钥对，PEM |
| `spring.go-zero-zrpc.tls.ca-file` | （空） | 信任签发客户端证书的 CA 包；设了就要求并校验客户端证书（双向 TLS） |
| `spring.go-zero-zrpc.tls.server-name`、`spring.go-zero-zrpc.tls.insecure-skip-verify` | （空）/ `false` | 共享块的客户端侧旋钮，对 server 无效 |

每个 family 里，应用的 `Server` bean 名为 `go-zero-rest` 或 `go-zero-zrpc`，starter 注册的
`gs.Server` bean 也是同一个名字。

## 装配 server

每个子包导出同一个接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它被调用一次，拿到 family 名和 `Config`，返回可直接服务的 server；starter 再把它包成 family 的
`ServerStarter`，由它负责生命周期。每个 family 必须有且只有一个 `Server` bean，名字就是 family
名；没有就构造失败。没有选择键。内建的 `NewInstance` 不注册成 bean，应用的 `Server` bean 在
`Build` 里调它，再在返回的 `Instance` 上挂自己的东西：rest 在 `Instance.REST` 上挂路由和中间件，
zrpc 通过 registrar 注册服务。`Server` 是 bean，所以路由或服务需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在 `Instance.REST` 上挂路由、中间件，或者通过
  registrar 注册服务。快速开始就是这个形态。
- **替换。** 按自己的方式构建 `Instance`：`NewInstance` 接受原生选项，rest 是
  `NewInstance(c, shared, opts...)`，zrpc 是 `NewInstance(c, shared, register, opts...)`，
  所以 `Server` bean 可以把想要的 `rest.RunOption` 或 `grpc.ServerOption` 直接交给它。
  生命周期仍由 starter 负责（`Run` 在就绪信号之后启动，`Stop` 执行 go-zero 的 shutdown 阶段）。

两个构造函数的第二个参数都是共享的 `*service.ServiceConf`，会覆盖到文件里那份之上。要用它的
`Server` bean 把它当可选 bean 注入；进程没有配置 `spring.go-zero.config-file` 时它就是 nil：

```go
gs.Provide(func(shared *service.ServiceConf) StarterGoZeroREST.Server { return &apiServer{shared} }, gs.TagArg("?")).Name("go-zero-rest")
```

不要在 `Server` bean 里按 `name` 分支，`scripts/check-driver-name.sh` 会拒绝。进程之间的差异放
`Config`，以及它指向的配置文件。

## 示例

每个示例都是独立模块，并用真实客户端自断言。除 naming 外都不需要外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`rest/examples/basic`](rest/examples/basic/) | 一个 REST server：原生 `conf/api.yaml`（名称、超时、中间件开关）、带注入 bean 的 `Server` bean、业务错误渲染，以及原生超时中间件切断 `/slow` |
| [`rest/examples/config`](rest/examples/config/) | 两条原生路径的分工：配置文件里的 `MaxBytes` 与中间件开关，`Server` bean 交给 `NewInstance` 的自定义 404 `rest.RunOption` |
| [`rest/examples/middleware`](rest/examples/middleware/) | 配置文件控制内置中间件，应用通过 `s.Use` 安装自己的中间件，go-zero 原生 recovery 把 panic 变成 500 且不拖垮 server |
| [`rest/examples/tls`](rest/examples/tls/) | 原生文件里的 `CertFile`/`KeyFile` 提供 HTTPS，证书在 wiring 前生成到 `certs/`；明文客户端被拒绝 |
| [`rest/examples/validation`](rest/examples/validation/) | `httpx.Parse` + `Validate`：缺字段和类型错误在解析阶段失败，越界值在 `Validate` 失败，handler 计数器证明它们都没进入业务代码 |
| [`rest/examples/observability`](rest/examples/observability/) | 文件里配置原生 Prometheus agent 与 `Telemetry{Batcher: "file"}` tracing；应用回读 metrics 和 span，完全离线 |
| [`rest/examples/stream`](rest/examples/stream/) | 通过 `http.Flusher` 发送 server-sent event；go-zero 原生超时 handler 跳过 `Accept: text/event-stream`，自测证明事件逐个 flush 而非缓冲 |
| [`rest/examples/websocket`](rest/examples/websocket/) | 原生 `rest.Server` 上的 WebSocket 路由：手写升级循环持有连接、每帧应答一帧；畸形帧得到应答而不断开连接 |
| [`zrpc/examples/basic`](zrpc/examples/basic/) | 一个 zrpc server：原生 `conf/greet.yaml`（超时、health），以及一个携带 unary 拦截器和消息大小限制（原生 `grpc.ServerOption`）的 `Server` bean |
| [`zrpc/examples/tls`](zrpc/examples/tls/) | TLS 凭证作为 `Server` bean 交给 `NewInstance` 的原生 `grpc.ServerOption`；其余配置归原生文件 |
| [`zrpc/examples/stream`](zrpc/examples/stream/) | 手写 `grpc.ServiceDesc` 的 server/client streaming；客户端直接用 `grpc.ClientConn.NewStream` |
| [`zrpc/examples/naming-etcd`](zrpc/examples/naming-etcd/) | etcd 注册是配置文件里的原生 `RpcServerConf.Etcd` 字段；`check.sh` 还断言关闭后 key 被撤销（需要 etcd） |
| [`zrpc/examples/observability`](zrpc/examples/observability/) | 配置文件里的原生 Prometheus 与 tracing agent，从 metrics endpoint 和 span 文件回读，完全离线 |
| [`examples/rest-zrpc`](examples/rest-zrpc/) | rest 与 zrpc 同进程：一个共享 `Greeter` bean 挂在两个协议后面，两个以各自 family 命名的 `Server` bean，进程级 `ServiceConf` 收口到共享的 `conf/service.yaml`，`SIGTERM` 同时关闭两个端口 |

## 生命周期

坏地址在配置绑定期失败，坏配置文件或 `Server` 返回错误在构造期失败，只有一个例外：zrpc 的
register 回调在 `Start` 内才运行（此时 `*grpc.Server` 才存在），starter
从 `Run` 返回该错误。`Run` 在 readiness 信号之后开始服务。go-zero 在 `Start`
内绑定 listener，绑定失败表现为 panic，starter 在 `Run` 的 goroutine 里把它 recover 成
`Run` 返回错误。go-zero 没有单 server 的 stop，因此 `Stop` 执行进程级 shutdown
（`proc.Shutdown`），与它自己的信号处理器相同。

## 需要知道的边界

- **每个 family 每进程一个 server。** go-zero 的 `proc.Shutdown`、`logx` 和
  agent 都是进程级的。横向扩展靠进程，不靠配置项。
- **端口冲突发现得晚（就绪信号之后）。** 构造期不探测地址；go-zero 对无法监听的
  地址会从 `Start` panic，starter 把它 recover 成 `Run` 返回错误，走统一关停。
- **go-zero 自带信号处理器。** 导入 starter 时 `core/proc` 在包 init 安装
  SIGTERM/SIGINT/SIGUSR1/SIGUSR2 处理器：SIGTERM 先约 1s wrapUp 再关闭监听器，
  约 5.5s 后再次发同一信号（默认动作杀进程），优雅关停超过这个窗口会被截断；可在共享
  `service.yaml` 的 `Shutdown.WrapUpTime` / `WaitTime` 调大。
- **原生文件必须完整。** 因为 `conf.Load` 会做必填校验，即使 `addr` 会覆盖，
  文件里仍必须写 `Host`/`Port`（rest）和 `ListenOn`（zrpc）。
- **两套日志。** go-zero 的 `logx` 与 Go-Spring logger 各自输出到控制台。
- **没有实例层。** 同时需要 REST 和 gRPC 时，分别配置
  `spring.go-zero-rest` 和 `spring.go-zero-zrpc`；它们是共享 go-zero 进程级
  shutdown 的两个 starter。每个原生 server 都会各自调用 `ServiceConf.SetUp`，
  所以进程级字段请统一配在共享的 `spring.go-zero.config-file` 里，而不是在
  两个协议文件里各写一份。
