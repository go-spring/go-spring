# starter-go-zero

[English](README.md) | [中文](README_CN.md)

`starter-go-zero` 把每个 `${spring.go-zero.<family>.<name>}` 条目变成一个 go-zero server bean，并
导出为 `gs.Server`。每个子包是独立的 starter，有自己的键族、Config 和 `Driver`；starter 不挂
路由、不注册服务——整个装配归 `Driver`。内置的 `DefaultDriver` 是标准装配：按条目配置构建的裸
原生 server。

| 子包 | 键族 | 原生 server | 追加式 | 替换式 |
| --- | --- | --- | --- | --- |
| `rest` | `spring.go-zero-rest.<name>` | `rest.Server`（HTTP、WebSocket） | 嵌入 `DefaultDriver`，在 `Server.REST()` 上挂路由 | `Config.RestConf` + `rest.MustNewServer` |
| `zrpc` | `spring.go-zero-zrpc.<name>` | `zrpc.RpcServer`（gRPC） | 只能在 `Server.ZRPC()` 上加拦截器/option——zrpc 没有注册句柄 | `Config.RpcServerConf` + `zrpc.MustNewServer(conf, register)` |

实例的 `driver` 键指定装配它的 `Driver` bean（`spring.<键族>.<name>.driver`）。一个进程可以同时
跑同一键族的多个条目，各自监听自己的地址。

```go
import (
	"context"

	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

type apiDriver struct {
	StarterGoZeroREST.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.REST().AddRoutes(routes)
	return svr, nil
}

func init() {
	gs.Provide(func() StarterGoZeroREST.Driver { return apiDriver{} }).Name("apiDriver")
}
```

## 配置

### rest（`${spring.go-zero-rest.<name>}`）

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero-rest.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.go-zero-rest.<name>.addr` | —（必填） | 监听 `host:port`；host 为空表示监听所有网卡；不配置则 server 不启动 |
| `spring.go-zero-rest.<name>.name` | `go-zero` | 服务名 |

### zrpc（`${spring.go-zero-zrpc.<name>}`）

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.go-zero-zrpc.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.go-zero-zrpc.<name>.addr` | —（必填） | 监听 `host:port`；不配置则 server 不启动 |
| `spring.go-zero-zrpc.<name>.name` | `go-zero` | 服务名 |

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`rest/example-basic`](rest/example-basic/) | 两个 REST 实例共用一个注入式 Driver bean；`httpx.OkJson` / `httpx.Error` 配进程级错误渲染器；`driver` 键选择 bean；`SIGTERM` 优雅停机 |
| [`zrpc/example-basic`](zrpc/example-basic/) | 两个 zrpc 实例共用一个替换式 Driver；原生 `RpcServerConf`（`Health`、`Timeout`）、unary 拦截器与 `grpc.ServerOption`；gRPC status 业务错误；`SIGTERM` 优雅停机 |
| [`rest/example-tls`](rest/example-tls/) | HTTPS 来自原生 `RestConf.CertFile` / `KeyFile`，证书生成到临时目录；替换式 Driver 设置这两个字段；断言 HTTPS 调用成功、明文调用被拒 |
| [`rest/example-validation`](rest/example-validation/) | 请求校验走 `httpx.Parse` + `Validate` 方法：缺必填字段和类型错误在解析阶段失败，越界值在 `Validate` 失败，handler 计数证明三者都没进入业务代码；应用自己的错误渲染器返回 400 |
| [`zrpc/example-tls`](zrpc/example-tls/) | TLS 来自 `grpc.Creds`，经 `RpcServer.AddOptions` 添加（conf 没有 TLS 字段）；客户端用 `zrpc.WithTransportCredentials`；断言 TLS 调用成功、明文调用被拒 |
| [`zrpc/example-stream`](zrpc/example-stream/) | 手写 `grpc.ServiceDesc` 中的服务端流与客户端流方法，通过替换式 Driver 注册；客户端直接用 `grpc.ClientConn.NewStream`，断言有序回包和干净的 `io.EOF`；完全离线 |
| [`zrpc/example-naming-etcd`](zrpc/example-naming-etcd/) | 两个 zrpc 实例经 `RpcServerConf.Etcd` 注册到同一个 etcd key（替换式 Driver 设置）；`RpcClientConf.Etcd` 客户端按 key 解析出两者，应用通过 `x-instance` 断言都命中；需要 etcd（`docker-compose.yml` + `check.sh`） |
| [`zrpc/example-observability`](zrpc/example-observability/) | go-zero 的 Prometheus agent（`ServiceConf.Prometheus` + 中间件）走单独端口，tracing 用 `ServiceConf.Telemetry{Batcher: "file"}` 把 span 写到 JSON-lines 文件；替换式 Driver 同时设置两者，应用自己 scrape 指标、读回 span；完全离线 |

每个示例都是独立模块，用真实客户端自断言。除 naming 示例外都不需要外部服务；naming 示例由
自己的 `check.sh` 启动 etcd。

## 生命周期

非法地址在构造期失败。`Run` 收到就绪信号后开始服务；go-zero 在 `Start` 内部绑定监听器，绑定失败
会 panic，这是它的原生行为。go-zero 没有按 server 的 stop，所以 `Stop` 执行 go-zero 的进程级
shutdown 阶段（`proc.Shutdown`，也就是它自己的信号处理跑的那组 listener）：进程内每个 go-zero
server 都关闭监听器并排空，`Run` 随之返回。

## 需要知道的边界

- **starter 只绑定三个键，不是原生配置的全部。** `Config.RestConf` 和 `Config.RpcServerConf`
  只填地址和名字，其余字段保持 Go 零值，而不是 go-zero 读配置文件时套用的
  `json:"default=..."` 默认值。因此原生中间件、超时和 zrpc 的 `Health` 都是关闭的，
  go-zero 的 tracing/metrics agent 也不启用，直到 Driver 自己设置。这是刻意的：starter 不附加
  自己的策略。
- **整个进程一个 shutdown 阶段。** go-zero 的 `proc.Shutdown` 被进程内所有 go-zero server
  共享，停掉其中任何一个都会同时关闭全部。实例配置是按条目的，生命周期是按进程的。
- **zrpc 的注册中心只有 `RpcServerConf.Etcd`。** starter 没有对应键：替换式 Driver 在
  `zrpc.MustNewServer` 之前设 `conf.Etcd`（`discov.EtcdConf{Hosts, Key}`），zrpc 在服务期间自动
  发布实例。`rest` 根本没有注册中心；需要时在 Driver 里用 `discov.NewPublisher` 发布。
- **tracing 和 metrics 是进程级 go-zero agent。** Driver 填 `ServiceConf.Telemetry` /
  `ServiceConf.Prometheus` 会对整个进程生效，而 go-zero 的 `once` 语义意味着先构造的 server 赢。
- **两套日志。** go-zero 的 `logx` 和 Go-Spring 的 logger 是两套，都会写到控制台。

## 哪些东西归应用

链路追踪、指标、logx writer、访问日志、恢复、熔断、限流、etcd 注册、治理都不内置。需要的话通过
Driver 设到原生 conf 上，或者在 Driver 里自己挂。
