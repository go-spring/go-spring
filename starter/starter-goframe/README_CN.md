# starter-goframe

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用中运行 GoFrame 的四类服务端。每个子包都是独立的 starter，拥有
自己的配置键族。GoFrame 支持同进程内多个独立服务端，因此每类都接受多个命名条目：

| 子包 | 配置键族 | 原生服务端 | 配置 | 代码接缝 |
| --- | --- | --- | --- | --- |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `addr`、`name` | `Server` bean（`Instance.HTTP` 上的原生 `*ghttp.Server`） |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `addr`、`name` | `Server` bean（`Instance.GRPC` 上的原生 `grpc.ServiceRegistrar`），原生 `grpc.ServerOption` 交给 `NewInstance` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `addr`、`name` | `Server` bean（`Instance.TCP` 上的原生 `*gtcp.Server`） |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server`（WebSocket） | `addr`、`name` | `Server` bean（`Instance.WS` 上的原生 `*ghttp.Server`） |

starter 只是负责绑定 endpoint 与身份。`addr` 必填，`name` 是原生的服务端名或服务名。
超时、TLS、拦截器链这些原生字段，Go-Spring 这边没有并行的配置键：`http`/`ws` 的
TLS 是 `EnableHTTPS`，由应用的 `Server` bean 在它装配的服务端上开启；gRPC 的凭据与
拦截器是 bean 交给 `NewInstance` 的 `grpc.ServerOption`；裸 TCP 处理器用 `SetHandler`
绑定。条目也不会被拍平：`spring.goframe-http.api` 与 `spring.goframe-http.admin` 是
两个服务端，不同键族的条目之间互不共享命名空间。

## 快速开始

http：

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

type apiServer struct{ repo *Repo }

func (s *apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config, runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	instance, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/greet", func(r *ghttp.Request) { r.Response.Write(s.repo.Greet()) })
	})
	return instance, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterGoFrameHTTP.Server { return &apiServer{repo} }).Name("api")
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

type apiServer struct{ provider *GreetProvider }

func (s *apiServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config, runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	instance, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServer(instance.GRPC, s.provider)
	return instance, nil
}

func init() {
	gs.Provide(func(provider *GreetProvider) StarterGoFrameGRPC.Server { return &apiServer{provider} }).Name("api")
}
```

```properties
spring.goframe-grpc.api.addr=127.0.0.1:8001
```

## 配置

四类服务端在各自前缀下绑定同样的键。

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-<proto>.<name>.addr` | —（必填） | 监听地址 `host:port` |
| `spring.goframe-<proto>.<name>.name` | `http`/`ws` 为 `<family>.<entry>`；`grpc`/`tcp` 为 `goframe-<proto>` | 原生服务端名或服务名。对 `http`/`ws` 来说，未配置时派生 `<family>.<entry>`，按条目唯一；显式配置的名字必须在进程内的 goframe HTTP 服务端中唯一 |

`<proto>` 为 `http`、`grpc`、`tcp` 或 `ws`。应用的 `Server` bean 名为 `<name>`，条目的
`gs.Server` bean 名为 `<family>.<name>`，例如 `goframe-http.api`。加了家族前缀之后，
同进程里的 `http.api` 服务端 bean 与 `tcp.api` 服务端 bean 就不会混在一起。

## 装配 server

每个子包导出的是同一个接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

它每个条目被调用一次，拿到条目名和 `Config`，返回可直接服务的 server；starter 再把它
包成条目的 `ServerStarter`，由它负责生命周期。每个条目 `spring.goframe-<proto>.<name>`
必须有且只有一个 `Server` bean，名字就是 `<name>`；没有就构造失败。没有选择键。内建的
`NewInstance`——按 `Config` 命名、监听配置地址、什么都不挂的原生服务端——不注册成
bean，应用的 `Server` bean 在 `Build` 里调它，再把自己的路由、服务或处理器挂上去。
`Server` 是 bean，所以这些路由或服务需要什么它就能注入什么。

两种定制形态：

- **在默认之上加。** 调 `NewInstance`，然后在 `Instance.HTTP`（`Group`、`BindHandler`）
  或 `Instance.WS` 上挂路由，在 `Instance.GRPC` 上注册服务，或者用
  `Instance.TCP.SetHandler` 绑定处理器。原生选项也可以跟着调用一起传：gRPC 的凭据与
  拦截器走 `NewInstance(config, opts...)`，TLS 走 `Instance.HTTP.EnableHTTPS`。快速
  开始就是这个形态。
- **替换。** 按自己的方式构建 `Instance`——自己的 `*ghttp.Server` 或 `*gtcp.Server`，
  手工配好并设上 `Addr`——从 `Server` bean 里直接返回它。生命周期仍由 starter 负责（`Run`
  在就绪信号之后启动，`Stop` 负责关闭）。对 `grpc` 来说，生命周期跑的是 `NewInstance`
  构建出来的那个 grpcx 服务端，所以 `Server` bean 总是从 `NewInstance` 起步，把自己的
  选项传进这个调用。

server 之间的差异放 `Config`；路由或服务不同的 server 就是另一个 `Server` bean。不要在
`Server` bean 里按 `name` 分支——`scripts/check-driver-name.sh` 会拒绝。starter 本身不注册
任何路由、服务、处理器或中间件。

## 示例

每个示例都是独立模块，用真实客户端自断言并打印 `SMOKE OK`。除两个 `naming-etcd`
示例外都不依赖外部服务。

| 目录 | 展示内容 |
| --- | --- |
| [`http/examples/basic`](http/examples/basic/) | 单服务端、一个注入 `Greeter` 的 `Server` bean、原生响应包裹中间件与 `group.Bind` + `g.Meta` 绑定的规范控制器 |
| [`http/examples/middleware`](http/examples/middleware/) | 应用自建的 request-id 与 CORS 中间件，以及 ghttp 原生 recover 把 panic 变成 500 而服务端继续存活 |
| [`http/examples/naming-etcd`](http/examples/naming-etcd/) | 服务端按 `name` 注册进 etcd（构造前 `gsvc.SetRegistry`），客户端用 `g.Client().Discovery` 以服务名为 URL host 访问；停机时注销（需要 docker：etcd） |
| [`http/examples/tls`](http/examples/tls/) | 在 `Instance.HTTP` 上用原生 `EnableHTTPS` 开启 HTTPS；明文请求被拒，错误 CA 客户端握手失败 |
| [`http/examples/validation`](http/examples/validation/) | 类型化处理器中的 `v` 标签校验；非法请求在业务代码之前被拒 |
| [`http/examples/observability`](http/examples/observability/) | ghttp 原生请求指标经 `otelmetric`/Prometheus 导出，原生 tracing 输出到 stdout |
| [`grpc/examples/basic`](grpc/examples/basic/) | 两个条目，各自由与自己同名的 `Server` bean 装配，含业务错误状态 |
| [`grpc/examples/tls`](grpc/examples/tls/) | TLS 凭据作为 `Server` bean 交给 `NewInstance` 的原生 `grpc.ServerOption`；明文调用被拒 |
| [`grpc/examples/stream`](grpc/examples/stream/) | 在 `Instance.GRPC` 上注册服务端流与双向流 RPC |
| [`grpc/examples/observability`](grpc/examples/observability/) | grpcx 原生 tracing 拦截器把服务端 span 输出到 stdout，完全离线 |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | 两个实例以同一服务名注册进 etcd，由同一个 `Server` 类型注册到两个条目名下装配；停机时注销（需要 docker：etcd） |
| [`tcp/examples/basic`](tcp/examples/basic/) | 用 `SetHandler` 在 `Instance.TCP` 上绑定行回显处理器，含业务错误回复 |
| [`ws/examples/basic`](ws/examples/basic/) | 在 `Instance.WS` 上绑定 WebSocket 回显处理器 |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP 与 gRPC 同进程：每个家族一个 `Server` bean，都注入同一个共享的 `Greeter` bean，真实客户端自断言 |

## 生命周期

`Server` 返回错误的话，在构造期失败。`Run` 在就绪信号之后启动所有服务端。`http`、
`ws`、`grpc` 使用 goframe 的非阻塞启动，并在 `Stop` 时走原生关闭；`tcp` 在 goroutine
中运行阻塞的 accept 循环，`Stop` 时关闭监听器。

## 需要注意的边界

- **对 `http` 与 `ws` 而言 `name` 是进程级键。** 两者都构建 `*ghttp.Server`，
  goframe 用一张命名注册表保存它们。两个条目同名——哪怕一个 `http` 一个 `ws`——
  就是同一个服务端。
- **响应包裹是应用的。** starter 不包任何东西；`ghttp.MiddlewareHandlerResponse`
  是 `Server` bean 自己的选择。
- **没有内建服务注册。** `grpcx`/`ghttp` 在构造服务端时快照 `gsvc` 的注册中心；
  需要注册时在构造前调用 `gsvc.SetRegistry`（`grpc/examples/naming-etcd`、
  `http/examples/naming-etcd`）。`gtcp` 则完全没有集成：应用在 Run 与 Stop 前后
  手工注册与注销。
- **裸 TCP 停机只关闭监听器。** 已建立的连接会保持到处理器返回并自行关闭
  `*gtcp.Conn`。
- **gRPC 有两条停机路径。** grpcx 会安装自己的 gproc 停机处理器；何时开始停机仍由
  Go-Spring 决定，且 `GracefulStop` 重复调用是安全的。
