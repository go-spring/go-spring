# starter-goframe

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 GoFrame 的四类服务端。每个子包都是独立的 starter，拥有
自己的配置键族。与 go-zero 不同，GoFrame 支持同进程内多个独立服务端，因此每类都接受
多个命名条目：

| 子包 | 配置键族 | 原生服务端 | 配置 | 代码接缝 |
| --- | --- | --- | --- | --- |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `addr`、`name`、`register-func` | `RegisterFunc`（原生 `*ghttp.Server`） |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `addr`、`name`、`register-func` | `RegisterFunc`（原生 `grpc.ServiceRegistrar`），另加 `OptionsFunc` 返回原生 `grpc.ServerOption` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `addr`、`name`、`register-func` | `RegisterFunc`（原生 `*gtcp.Server`） |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server`（WebSocket） | `addr`、`name`、`register-func` | `RegisterFunc`（原生 `*ghttp.Server`） |

这样拆分的理由：

- **starter 只绑定 endpoint 与身份。** `addr` 必填；`name` 是原生服务端/服务名。
  超时、TLS、拦截器链等原生字段没有并行的 Go-Spring 键。
- **原生代码留在原位。** `http`/`ws` 的 TLS 是 `RegisterFunc` 拿到的服务端上的
  `EnableHTTPS`；gRPC 的凭据与拦截器是 `OptionsFunc` 返回的 `grpc.ServerOption`；
  裸 TCP 处理器用 `SetHandler` 绑定。
- **唯一的注册接缝是必填的。** 每个已配置条目都必须有 `RegisterFunc` bean；
  缺失时启动失败，而不是静默不提供任何服务。
- **条目不会被拍平。** GoFrame 支持同进程多个服务端，所以
  `spring.goframe-http.api` 与 `spring.goframe-http.admin` 是两个服务端，而非一个。
  不同键族之间互不共享命名空间。

## 快速开始

http：

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	gs.Provide(func(repo *Repo) StarterGoFrameHTTP.RegisterFunc {
		return func(name string, s *StarterGoFrameHTTP.Server) error {
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.GET("/greet", func(r *ghttp.Request) { r.Response.Write(repo.Greet()) })
			})
			return nil
		}
	})
}
```

```properties
spring.goframe-http.api.addr=127.0.0.1:8000
```

grpc：

```go
import (
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
)

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoFrameGRPC.RegisterFunc {
		return func(name string, s *StarterGoFrameGRPC.Server) error {
			greet.RegisterGreetServer(s.GRPC(), provider)
			return nil
		}
	})
}
```

```properties
spring.goframe-grpc.api.addr=127.0.0.1:8001
```

## 配置

四类服务端在各自前缀下绑定同样的三个键。

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-<proto>.<name>.addr` | —（必填） | 监听地址 `host:port`。 |
| `spring.goframe-<proto>.<name>.name` | `goframe` | 原生服务端/服务名。`http` 与 `ws` 要求它在进程内唯一。 |
| `spring.goframe-<proto>.<name>.register-func` | — | `RegisterFunc` bean 名。留空表示容器内唯一的那一个；出现多个时留空即歧义错误。 |

`<proto>` 为 `http`、`grpc`、`tcp` 或 `ws`。条目的服务端 bean 名为
`<family>.<name>`，例如 `goframe-http.api`。加家族前缀是刻意的：同进程可能有
`http.api` 与 `tcp.api`，裸实例名会冲突。

## 示例

每个示例都是独立模块，用真实客户端自断言并打印 `SMOKE OK`。除
`grpc/examples/naming-etcd` 外都不依赖外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`http/examples/basic`](http/examples/basic/) | 单服务端、注入式 `RegisterFunc`、原生响应包裹中间件与类型化处理器 |
| [`http/examples/middleware`](http/examples/middleware/) | 应用自建的 request-id 与 CORS 中间件，以及 ghttp 原生 recover 把 panic 变成 500 而服务端继续存活 |
| [`http/examples/tls`](http/examples/tls/) | 在 `RegisterFunc` 中用原生 `EnableHTTPS` 开启 HTTPS；明文请求被拒，错误 CA 客户端握手失败 |
| [`http/examples/validation`](http/examples/validation/) | 类型化处理器中的 `v` 标签校验；非法请求在业务代码之前被拒 |
| [`http/examples/observability`](http/examples/observability/) | ghttp 原生请求指标经 `otelmetric`/Prometheus 导出，原生 tracing 输出到 stdout |
| [`grpc/examples/basic`](grpc/examples/basic/) | 一个 `RegisterFunc` 分发两个条目，含业务错误状态 |
| [`grpc/examples/tls`](grpc/examples/tls/) | TLS 凭据作为 `OptionsFunc` 返回的原生 `grpc.ServerOption`；明文调用被拒 |
| [`grpc/examples/stream`](grpc/examples/stream/) | 在 `Server.GRPC()` 上注册服务端流与双向流 RPC |
| [`grpc/examples/observability`](grpc/examples/observability/) | grpcx 原生 tracing 拦截器把服务端 span 输出到 stdout，完全离线 |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | 两个实例以同一服务名注册进 etcd；停机时注销（需要 docker：etcd） |
| [`tcp/examples/basic`](tcp/examples/basic/) | 用 `SetHandler` 绑定行回显处理器，含业务错误回复 |
| [`ws/examples/basic`](ws/examples/basic/) | 在 `Server.WS()` 上绑定 WebSocket 回显处理器 |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP 与 gRPC 同进程：一个共享 `Greeter` bean 挂在两个协议后面，真实客户端自断言 |

## 注册接缝

`RegisterFunc` 每个条目调用一次，参数是该条目的名字与实时服务端。两种形态：

- **单分发器。** 一个 bean；所有条目都不写 `register-func`，函数按 `name` 分支。
- **每条目一个 bean。** N 个命名 bean；每个条目用 `register-func` 指名自己的。

两种形态不能通过空键混用：一旦容器内存在多个 `RegisterFunc` bean，省略
`register-func` 的条目就是歧义错误。starter 本身不注册任何路由、服务、处理器或
中间件。

## 生命周期

地址错误、`OptionsFunc` 错误或 `RegisterFunc` 错误都在构造期失败。`Run` 在就绪信号
之后启动所有服务端。`http`、`ws`、`grpc` 使用 goframe 的非阻塞启动，并在 `Stop`
时走原生关闭；`tcp` 在 goroutine 中运行阻塞的 accept 循环，`Stop` 时关闭监听器。

## 需要注意的边界

- **对 `http` 与 `ws` 而言 `name` 是进程级键。** 两者都构建 `*ghttp.Server`，
  goframe 用一张命名注册表保存它们。两个条目同名——哪怕一个 `http` 一个 `ws`——
  就是同一个服务端。
- **响应包裹是应用的。** starter 不包任何东西；`ghttp.MiddlewareHandlerResponse`
  是 `RegisterFunc` 自己的选择。
- **没有内建服务注册。** `grpcx`/`ghttp` 在构造服务端时快照 `gsvc` 的注册中心；
  需要注册时在构造前调用 `gsvc.SetRegistry`。
- **裸 TCP 停机只关闭监听器。** 已建立的连接会保持到处理器返回并自行关闭
  `*gtcp.Conn`。
- **gRPC 有两条停机路径。** grpcx 会安装自己的 gproc 停机处理器；何时开始停机仍由
  Go-Spring 决定，且 `GracefulStop` 重复调用是安全的。
