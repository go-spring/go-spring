# starter-goframe

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 GoFrame 的四类服务端。每个子包都是独立的 starter，拥有
自己的配置键族。与 go-zero 不同，GoFrame 支持同进程内多个独立服务端，因此每类都接受
多个命名条目：

| 子包 | 配置键族 | 原生服务端 | 配置 | 代码接缝 |
| --- | --- | --- | --- | --- |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `addr`、`name`、`driver` | `Driver` bean（原生 `*ghttp.Server`） |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `addr`、`name`、`driver` | `Driver` bean（原生 `grpc.ServiceRegistrar`），原生 `grpc.ServerOption` 交给 `NewServer` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `addr`、`name`、`driver` | `Driver` bean（原生 `*gtcp.Server`） |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server`（WebSocket） | `addr`、`name`、`driver` | `Driver` bean（原生 `*ghttp.Server`） |

这样拆分的理由：

- **starter 只绑定 endpoint 与身份。** `addr` 必填；`name` 是原生服务端/服务名。
  超时、TLS、拦截器链等原生字段没有并行的 Go-Spring 键。
- **原生代码留在原位。** `http`/`ws` 的 TLS 是 `Driver` 拿到的服务端上的
  `EnableHTTPS`；gRPC 的凭据与拦截器是 driver 交给 `NewServer` 的 `grpc.ServerOption`；
  裸 TCP 处理器用 `SetHandler` 绑定。
- **唯一的代码接缝负责装配。** 每个子包注册一个 `DefaultDriver`——对 `Config` 调
  `NewServer`，什么都不挂——应用的 `Driver` bean 在它之上构建；条目的 `driver` 键指名它。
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

type apiDriver struct{ repo *Repo }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/greet", func(r *ghttp.Request) { r.Response.Write(d.repo.Greet()) })
	})
	return s, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterGoFrameHTTP.Driver { return &apiDriver{repo} }).Name("api")
}
```

```properties
spring.goframe-http.api.addr=127.0.0.1:8000
spring.goframe-http.api.driver=api
```

grpc：

```go
import (
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
)

type apiDriver struct{ provider *GreetProvider }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	s, err := StarterGoFrameGRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServer(s.GRPC(), d.provider)
	return s, nil
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoFrameGRPC.Driver { return &apiDriver{provider} }).Name("api")
}
```

```properties
spring.goframe-grpc.api.addr=127.0.0.1:8001
spring.goframe-grpc.api.driver=api
```

## 配置

四类服务端在各自前缀下绑定同样的键。

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-<proto>.default-driver` | — | 没写自己 `driver` 的条目都用的 `Driver` bean。在基线里写一次，不用逐条目写 |
| `spring.goframe-<proto>.<name>.addr` | —（必填） | 监听地址 `host:port`。 |
| `spring.goframe-<proto>.<name>.name` | `goframe` | 原生服务端/服务名。`http` 与 `ws` 要求它在进程内唯一。 |
| `spring.goframe-<proto>.<name>.driver` | `spring.goframe-<proto>.default-driver` | `Driver` bean 名。留空表示容器内唯一的那一个；出现多个时留空即歧义错误。 |

`<proto>` 为 `http`、`grpc`、`tcp` 或 `ws`。条目的服务端 bean 名为
`<family>.<name>`，例如 `goframe-http.api`。加家族前缀是刻意的：同进程可能有
`http.api` 与 `tcp.api`，裸实例名会冲突。

## 示例

每个示例都是独立模块，用真实客户端自断言并打印 `SMOKE OK`。除两个
`naming-etcd` 示例外都不依赖外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`http/examples/basic`](http/examples/basic/) | 单服务端、注入式 `Driver`、原生响应包裹中间件与 `group.Bind` + `g.Meta` 绑定的规范控制器 |
| [`http/examples/middleware`](http/examples/middleware/) | 应用自建的 request-id 与 CORS 中间件，以及 ghttp 原生 recover 把 panic 变成 500 而服务端继续存活 |
| [`http/examples/naming-etcd`](http/examples/naming-etcd/) | 服务端按 `name` 注册进 etcd（构造前 `gsvc.SetRegistry`），客户端用 `g.Client().Discovery` 以服务名为 URL host 访问；停机时注销（需要 docker：etcd） |
| [`http/examples/tls`](http/examples/tls/) | 在 `Driver` 中用原生 `EnableHTTPS` 开启 HTTPS；明文请求被拒，错误 CA 客户端握手失败 |
| [`http/examples/validation`](http/examples/validation/) | 类型化处理器中的 `v` 标签校验；非法请求在业务代码之前被拒 |
| [`http/examples/observability`](http/examples/observability/) | ghttp 原生请求指标经 `otelmetric`/Prometheus 导出，原生 tracing 输出到 stdout |
| [`grpc/examples/basic`](grpc/examples/basic/) | 两个条目各自由具名 `Driver` 装配，含业务错误状态 |
| [`grpc/examples/tls`](grpc/examples/tls/) | TLS 凭据作为 `Driver` 交给 `NewServer` 的原生 `grpc.ServerOption`；明文调用被拒 |
| [`grpc/examples/stream`](grpc/examples/stream/) | 在 `Server.GRPC()` 上注册服务端流与双向流 RPC |
| [`grpc/examples/observability`](grpc/examples/observability/) | grpcx 原生 tracing 拦截器把服务端 span 输出到 stdout，完全离线 |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | 两个实例以同一服务名注册进 etcd；停机时注销（需要 docker：etcd） |
| [`tcp/examples/basic`](tcp/examples/basic/) | 用 `SetHandler` 绑定行回显处理器，含业务错误回复 |
| [`ws/examples/basic`](ws/examples/basic/) | 在 `Server.WS()` 上绑定 WebSocket 回显处理器 |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP 与 gRPC 同进程：一个共享 `Greeter` bean 挂在两个协议后面，真实客户端自断言 |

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
两种形态：

- **所有条目一个 Driver。** 每个 server 同一套装配（`grpc/examples/naming-etcd`），差异放 `Config`。
  在 `default-driver` 里指名。
- **每个条目一个 Driver。** 路由或服务不同的 server（`grpc/examples/basic`）；每个条目用 `driver` 指名。

driver 不会按传入的 name 分支——`scripts/check-driver-name.sh` 会拒绝。原生选项是 driver 里的普通工作：
`http`/`ws` 的 TLS 是引擎上的 `EnableHTTPS`，gRPC 的凭据与拦截器是传给 `NewServer(name, c, opts...)` 的
`grpc.ServerOption`。starter 本身不注册任何路由、服务、处理器或中间件；落在 `DefaultDriver` 上的 server
不提供应用的任何东西。

## 生命周期

地址错误或 `Driver` 返回错误都在构造期失败。`Run` 在就绪信号
之后启动所有服务端。`http`、`ws`、`grpc` 使用 goframe 的非阻塞启动，并在 `Stop`
时走原生关闭；`tcp` 在 goroutine 中运行阻塞的 accept 循环，`Stop` 时关闭监听器。

## 需要注意的边界

- **对 `http` 与 `ws` 而言 `name` 是进程级键。** 两者都构建 `*ghttp.Server`，
  goframe 用一张命名注册表保存它们。两个条目同名——哪怕一个 `http` 一个 `ws`——
  就是同一个服务端。
- **响应包裹是应用的。** starter 不包任何东西；`ghttp.MiddlewareHandlerResponse`
  是 `Driver` 自己的选择。
- **没有内建服务注册。** `grpcx`/`ghttp` 在构造服务端时快照 `gsvc` 的注册中心；
  需要注册时在构造前调用 `gsvc.SetRegistry`。
- **裸 TCP 停机只关闭监听器。** 已建立的连接会保持到处理器返回并自行关闭
  `*gtcp.Conn`。
- **gRPC 有两条停机路径。** grpcx 会安装自己的 gproc 停机处理器；何时开始停机仍由
  Go-Spring 决定，且 `GracefulStop` 重复调用是安全的。
