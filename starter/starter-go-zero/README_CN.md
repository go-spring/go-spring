# starter-go-zero

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 go-zero 的两类 server。每个子包都是独立 starter，
拥有自己的配置前缀。每进程只有一个 server，所以两套 key 都没有实例名：

| 子包 | 配置前缀 | 原生 server | 配置方式 | 代码 seam |
| --- | --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest` | `rest.Server`（HTTP、WebSocket） | 原生 `rest.RestConf` 文件 | `Driver` bean：原生 `rest.RunOption` 加路由 |
| `zrpc` | `spring.go-zero-zrpc` | `zrpc.RpcServer`（gRPC） | 原生 `zrpc.RpcServerConf` 文件 | `Driver` bean：原生 `grpc.ServerOption` 加服务 |

分工是这个 starter 的核心：

- **原生配置归原生。** `rest.RestConf` / `zrpc.RpcServerConf` 由 go-zero 自己的
  `conf.Load` 从 `config-file` 加载。TLS、超时、请求体/连接上限、health、etcd
  注册、内置中间件开关、tracing/metrics agent 都用 go-zero 的 key 配置，不再
  镜像成一套 Go-Spring key。
- **starter 只绑定 endpoint。** `addr` 必填，并始终覆盖文件里的
  `Host`/`Port`（rest）或 `ListenOn`（zrpc）；`name` 可选覆盖文件里的服务名。
- **只有一个代码 seam 负责装配。** 应用的 `Driver` bean 负责挂路由（rest）或注册服务（zrpc），
  并携带原生代码选项——只承载 go-zero 用代码表达、配置文件表达不了的部分：`rest.RunOption`
  （自定义 404、CORS、文件路由）和 `grpc.ServerOption`（TLS 凭证、拦截器、消息大小限制）。
  每个 starter 注册一个 `DefaultDriver`（标准装配，什么都不挂），族级 `driver` 键指名应用的 driver。

## 快速开始

两个 server 同进程运行时，它们共用的进程级 `service.ServiceConf`（`Mode`、`Log`、
`Telemetry`、`DevServer`、`Shutdown`、`Profiling`）只从 `spring.go-zero.config-file`
加载一次，再分别覆盖到两个 server 上；各协议文件只保留自己的字段和 `Name`。
参见 [`examples/rest-zrpc`](examples/rest-zrpc/)。

rest：

```go
type apiDriver struct{ ctrl *Controller }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	s, err := StarterGoZeroREST.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	routes(s.REST(), d.ctrl)
	return s, nil
}

func init() {
	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.Driver { return &apiDriver{ctrl} }).Name("api")
}
```

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=etc/api.yaml
spring.go-zero-rest.driver=api
```

zrpc：

```go
type apiDriver struct{ provider *GreetProvider }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	// zrpc 在 server 启动时才构建 *grpc.Server，所以注册是交给 NewServer 的 ServiceRegistrar。
	return StarterGoZeroZRPC.NewServer(c, nil, func(_ string, s *grpc.Server) error {
		return greet.RegisterGreetServer(s, d.provider)
	})
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.Driver { return &apiDriver{provider} }).Name("api")
}
```

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=etc/greet.yaml
spring.go-zero-zrpc.driver=api
```

`conf.Load` 会应用 go-zero 的 `json:"default=..."` 默认值，因此原生文件的行为
与普通 go-zero 服务完全一致。也正因如此，文件必须是完整的原生配置：rest 需要
`Name`、`Host`、`Port`，zrpc 需要 `Name`、`ListenOn`；starter 的 `addr`
随后覆盖 endpoint。

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero.config-file` | — | 进程内所有 go-zero server 共用的原生 `ServiceConf` 文件，由 `conf.Load` 加载 |
| `spring.go-zero-rest.addr` | —（必填） | 监听 `host:port`；host 为空表示 `0.0.0.0` |
| `spring.go-zero-rest.name` | 文件值，否则 `go-zero` | 原生服务名 |
| `spring.go-zero-rest.config-file` | — | 原生 go-zero 配置（`.yaml`、`.yml`、`.json`、`.json5`、`.toml`），由 `conf.Load` 加载 |
| `spring.go-zero-rest.driver` | — | 装配 server 的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——应用贡献了自己的之后就是歧义错误，需指名 |
| `spring.go-zero-zrpc.addr` | —（必填） | gRPC 监听地址 |
| `spring.go-zero-zrpc.name` | 文件值，否则 `go-zero` | 原生服务名 |
| `spring.go-zero-zrpc.config-file` | — | 原生 go-zero 配置，由 `conf.Load` 加载 |
| `spring.go-zero-zrpc.driver` | — | 装配 server 的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——应用贡献了自己的之后就是歧义错误，需指名 |

## 装配 server

每个子包导出同一个接缝：

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

starter 无条件注册内建的 `DefaultDriver`——对原生配置调 `NewServer`，什么都不挂——应用贡献自己的 `Driver` bean，
由 `driver` 键选中。driver 是 bean，所以路由或服务需要什么它就能注入什么。原生选项是它里面的普通工作：
driver 自己用想要的 `rest.RunOption` / `grpc.ServerOption` 调 `NewServer(c, shared, opts...)`（rest）或
`NewServer(c, shared, register, opts...)`（zrpc）；共享的 `*service.ServiceConf` 是它按可选注入（`TagArg("?")`）
拿到的 bean。落在 `DefaultDriver` 上的 server 不挂路由、不注册服务。不要在 driver 里按 `name` 分支——
`scripts/check-driver-name.sh` 会拒绝。

## 示例

每个示例都是独立模块，并用真实客户端自断言。除 naming 外都不需要外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`rest/examples/basic`](rest/examples/basic/) | 一个 REST server：原生 `conf/api.yaml`（名称、超时、中间件开关）、带注入 bean 的 `Driver`、业务错误渲染，以及原生超时中间件切断 `/slow` |
| [`rest/examples/config`](rest/examples/config/) | 两条原生路径的分工：配置文件里的 `MaxBytes` 与中间件开关，`Driver` 以 `rest.RunOption` 提供的自定义 404 |
| [`rest/examples/middleware`](rest/examples/middleware/) | 配置文件控制内置中间件，应用通过 `s.Use` 安装自己的中间件，go-zero 原生 recovery 把 panic 变成 500 且不拖垮 server |
| [`rest/examples/tls`](rest/examples/tls/) | 原生文件里的 `CertFile`/`KeyFile` 提供 HTTPS，证书在 wiring 前生成到 `certs/`；明文客户端被拒绝 |
| [`rest/examples/validation`](rest/examples/validation/) | `httpx.Parse` + `Validate`：缺字段和类型错误在解析阶段失败，越界值在 `Validate` 失败，handler 计数器证明它们都没进入业务代码 |
| [`rest/examples/observability`](rest/examples/observability/) | 文件里配置原生 Prometheus agent 与 `Telemetry{Batcher: "file"}` tracing；应用回读 metrics 和 span，完全离线 |
| [`rest/examples/stream`](rest/examples/stream/) | 通过 `http.Flusher` 发送 server-sent event；go-zero 原生超时 handler 跳过 `Accept: text/event-stream`，自测证明事件逐个 flush 而非缓冲 |
| [`rest/examples/websocket`](rest/examples/websocket/) | 原生 `rest.Server` 上的 WebSocket 路由：手写升级循环持有连接、每帧应答一帧；畸形帧得到应答而不断开连接 |
| [`zrpc/examples/basic`](zrpc/examples/basic/) | 一个 zrpc server：原生 `conf/greet.yaml`（超时、health），以及一个携带 unary 拦截器和消息大小限制（原生 `grpc.ServerOption`）的 `Driver` |
| [`zrpc/examples/tls`](zrpc/examples/tls/) | TLS 凭证作为 `Driver` 交出的原生 `grpc.ServerOption`；其余配置归原生文件 |
| [`zrpc/examples/stream`](zrpc/examples/stream/) | 手写 `grpc.ServiceDesc` 的 server/client streaming；客户端直接用 `grpc.ClientConn.NewStream` |
| [`zrpc/examples/naming-etcd`](zrpc/examples/naming-etcd/) | etcd 注册是配置文件里的原生 `RpcServerConf.Etcd` 字段；`check.sh` 还断言关闭后 key 被撤销（需要 etcd） |
| [`zrpc/examples/observability`](zrpc/examples/observability/) | 配置文件里的原生 Prometheus 与 tracing agent，从 metrics endpoint 和 span 文件回读，完全离线 |
| [`examples/rest-zrpc`](examples/rest-zrpc/) | rest 与 zrpc 同进程：一个共享 `Greeter` bean 挂在两个协议后面，进程级 `ServiceConf` 收口到共享的 `conf/service.yaml`，`SIGTERM` 同时关闭两个端口 |

## 生命周期

配置坏文件、坏地址或 `Driver` 返回错误都在构造期失败——zrpc 例外：
它的 register 回调在 `Start` 内才运行（此时 `*grpc.Server` 才存在），starter
从 `Run` 返回该错误。`Run` 在 readiness 信号之后开始服务。go-zero 在 `Start`
内绑定 listener，绑定失败表现为 panic，这是它的原生行为。go-zero 没有单
server 的 stop，因此 `Stop` 执行进程级 shutdown（`proc.Shutdown`），与它自己的
信号处理器相同。

## 需要知道的边界

- **每个 family 每进程一个 server。** go-zero 的 `proc.Shutdown`、`logx` 和
  agent 都是进程级的。横向扩展靠进程，不靠配置项。
- **端口冲突发现得晚，且是 panic。** 构造期不探测地址；go-zero 对无法监听的
  地址会从 `Start` panic，Go-Spring 运行时把它变成启动失败。
- **原生文件必须完整。** 因为 `conf.Load` 会做必填校验，即使 `addr` 会覆盖，
  文件里仍必须写 `Host`/`Port`（rest）和 `ListenOn`（zrpc）。
- **两套日志。** go-zero 的 `logx` 与 Go-Spring logger 各自输出到控制台。
- **没有实例层。** 同时需要 REST 和 gRPC 时，分别配置
  `spring.go-zero-rest` 和 `spring.go-zero-zrpc`；它们是共享 go-zero 进程级
  shutdown 的两个 starter。每个原生 server 都会各自调用 `ServiceConf.SetUp`，
  所以进程级字段请统一配在共享的 `spring.go-zero.config-file` 里，而不是在
  两个协议文件里各写一份。
