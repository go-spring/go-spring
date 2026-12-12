# starter-go-zero

[English](README.md) | [中文](README_CN.md)

`starter-go-zero` 把 go-zero 的两个 server 家族变成 Go-Spring server bean。每个子包是独立的
starter，有自己的键族和 Config。每个进程只有一个 server，所以两个键都不带实例名：

| 子包 | 键 | 原生 server | 扩展点 |
| --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest` | `rest.Server`（HTTP、WebSocket） | `RegisterFunc func(*rest.Server) error`、`OptionsFunc func(Config, *rest.RestConf) error` |
| `zrpc` | `spring.go-zero-zrpc` | `zrpc.RpcServer`（gRPC） | `RegisterFunc func(*grpc.Server) error`、`OptionsFunc func(Config, *zrpc.RpcServerConf) ([]grpc.ServerOption, error)` |

starter 不挂路由、不注册服务。应用提供一个 `RegisterFunc` bean——没有它就不创建 server bean
——需要原生设置时再提供 `OptionsFunc` bean，它会替换 starter 的 no-op 默认 bean。

## 配置

### rest（`spring.go-zero-rest`）

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero-rest.addr` | —（必填） | 监听 `host:port`；host 为空表示监听所有网卡；不配置则 server 不存在 |
| `spring.go-zero-rest.name` | `go-zero` | 服务名 |

### zrpc（`spring.go-zero-zrpc`）

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero-zrpc.addr` | —（必填） | 监听 `host:port`；不配置则 server 不存在 |
| `spring.go-zero-zrpc.name` | `go-zero` | 服务名 |

## 用法

rest：

```go
import (
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	gs.Provide(func(ctrl *Controller) StarterGoZeroREST.RegisterFunc {
		return func(s *rest.Server) error {
			s.AddRoutes(routes(ctrl))
			return nil
		}
	})

	// 可选：构造前调整原生 RestConf（TLS、超时、CORS、中间件、
	// go-zero tracing/metrics agent）。
	gs.Provide(func() StarterGoZeroREST.OptionsFunc {
		return func(c StarterGoZeroREST.Config, conf *rest.RestConf) error {
			conf.CertFile = "server.crt"
			conf.KeyFile = "server.key"
			return nil
		}
	})
}
```

zrpc：

```go
import (
	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoZeroZRPC.RegisterFunc {
		return func(s *grpc.Server) error {
			greet.RegisterGreetServer(s, provider)
			return nil
		}
	})

	gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
		return func(c StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
			conf.Etcd = discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet.rpc"}
			return []grpc.ServerOption{grpc.MaxRecvMsgSize(4 << 20)}, nil
		}
	})
}
```

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`rest/example-basic`](rest/example-basic/) | 一个 REST server，由注入 handler bean 的 `RegisterFunc` 挂载路由；`httpx.OkJson` / `httpx.Error` 配进程级错误渲染器；`SIGTERM` 优雅停机 |
| [`zrpc/example-basic`](zrpc/example-basic/) | 一个 zrpc server；`OptionsFunc` 设置 `RpcServerConf`（`Health`、`Timeout`）并返回 unary 拦截器与 `grpc.ServerOption`；`RegisterFunc` 注册服务；gRPC status 业务错误；`SIGTERM` 优雅停机 |
| [`rest/example-tls`](rest/example-tls/) | HTTPS 来自 `OptionsFunc` 设置的 `RestConf.CertFile` / `KeyFile`，证书生成到临时目录；断言 HTTPS 调用成功、明文调用被拒 |
| [`rest/example-validation`](rest/example-validation/) | 请求校验走 `httpx.Parse` + `Validate` 方法：缺必填字段和类型错误在解析阶段失败，越界值在 `Validate` 失败，handler 计数证明三者都没进入业务代码；应用自己的错误渲染器返回 400 |
| [`zrpc/example-tls`](zrpc/example-tls/) | TLS 来自 `OptionsFunc` 返回的 `grpc.Creds`（conf 没有 TLS 字段）；客户端用 `zrpc.WithTransportCredentials`；断言 TLS 调用成功、明文调用被拒 |
| [`zrpc/example-stream`](zrpc/example-stream/) | 手写 `grpc.ServiceDesc` 中的服务端流与客户端流方法，由 `RegisterFunc` 注册；客户端直接用 `grpc.ClientConn.NewStream`，断言有序回包和干净的 `io.EOF`；完全离线 |
| [`zrpc/example-naming-etcd`](zrpc/example-naming-etcd/) | 一个 zrpc server 经 `RpcServerConf.Etcd`（由 `OptionsFunc` 设置）注册到 etcd key；`RpcClientConf.Etcd` 客户端按 key 解析；`check.sh` 还断言停机后 key 被注销；需要 etcd（`docker-compose.yml` + `check.sh`） |
| [`zrpc/example-observability`](zrpc/example-observability/) | go-zero 的 Prometheus agent（`ServiceConf.Prometheus` + 中间件）走单独端口，tracing 用 `ServiceConf.Telemetry{Batcher: "file"}` 把 span 写到 JSON-lines 文件；`OptionsFunc` 同时设置两者，应用自己 scrape 指标、读回 span；完全离线 |

每个示例都是独立模块，用真实客户端自断言。除 naming 示例外都不需要外部服务；naming 示例由
自己的 `check.sh` 启动 etcd。

## 生命周期

非法地址或 `OptionsFunc` 错误在构造期失败。`Run` 收到就绪信号后开始服务；go-zero 在 `Start`
内部绑定监听器，绑定失败会 panic，这是它的原生行为。go-zero 没有按 server 的 stop，所以 `Stop`
执行 go-zero 的进程级 shutdown 阶段（`proc.Shutdown`，也就是它自己的信号处理跑的那组
listener）：进程内每个 go-zero server 都关闭监听器并排空，`Run` 随之返回。

zrpc 的 register 回调在 server 启动时才执行，因为 `*grpc.Server` 到 `Start` 内才存在。因此
`RegisterFunc` 的错误无法让 `NewServer` 失败，而是由 `Run` 作为启动错误返回。

## 需要知道的边界

- **starter 只绑定两个键，不是原生配置的全部。** `Config.RestConf` 和 `Config.RpcServerConf`
  只填地址和名字，其余字段保持 Go 零值，而不是 go-zero 读配置文件时套用的
  `json:"default=..."` 默认值。因此原生中间件、超时和 zrpc 的 `Health` 都是关闭的，
  go-zero 的 tracing/metrics agent 也不启用，直到 `OptionsFunc` 自己设置。这是刻意的：starter
  不附加自己的策略。
- **每个家族每个进程一个 server。** go-zero 的 `proc.Shutdown` 被进程内所有 go-zero server
  共享，tracing/metrics agent 也是进程级的；一个进程跑多个实例不是这个模型。横向扩展用多进程
  + 注册中心。
- **zrpc 的注册中心只有 `RpcServerConf.Etcd`。** starter 没有对应键：`OptionsFunc` 在
  `zrpc.MustNewServer` 之前设 `conf.Etcd`（`discov.EtcdConf{Hosts, Key}`），zrpc 在服务期间
  发布实例，停机时注销 lease。`rest` 根本没有注册中心；需要时用 `discov.NewPublisher` 发布。
- **tracing 和 metrics 是进程级 go-zero agent。** `OptionsFunc` 填
  `ServiceConf.Telemetry` / `ServiceConf.Prometheus` 会对整个进程生效，而 go-zero 的 `once`
  语义意味着先构造的 server 赢。
- **两套日志。** go-zero 的 `logx` 和 Go-Spring 的 logger 是两套，都会写到控制台。

## 哪些东西归应用

链路追踪、指标、logx writer、访问日志、恢复、熔断、限流、etcd 注册、治理都不内置。需要的话在
`OptionsFunc` 里设到原生 conf 上，或在 `RegisterFunc` 里自己注册。
