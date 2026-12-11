# starter-goframe

[English](README.md) | [中文](README_CN.md)


`starter-goframe` 把每个 `${spring.goframe-<protocol>.<name>}` 条目变成一个 goframe server bean，并导出为 `gs.Server`。
每个子包是独立的 starter，有自己的键族、Config 和 `Driver`；starter 不挂路由、不注册服务——整个装配归 `Driver`。
内置的 `DefaultDriver` 是标准装配：按条目配置构建的裸原生 server。

| 子包 | 键族 | 原生 server | 追加式 | 替换式 |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | 在 `Server.GRPC()` 上注册服务 | `Config.GrpcServerConfig` + `grpcx.Server.New` |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | 在 `Server.HTTP()` 上挂路由组和中间件 | 自己构建 `*ghttp.Server` |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | 在 `Server.TCP()` 上绑定 handler | 自己构建 `*gtcp.Server` |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server`（WebSocket） | 在 `Server.WS()` 上绑定升级路由 | 自己构建 `*ghttp.Server` |
实例的 `driver` 键指定装配它的 `Driver` bean（`spring.<键族>.<name>.driver`）。

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

type apiDriver struct {
	StarterGoFrameHTTP.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// 响应包装是应用自己的中间件。
	svr.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		group.ALL("/hello", hello)
	})
	return svr, nil
}

func init() {
	gs.Provide(func() StarterGoFrameHTTP.Driver { return apiDriver{} }).Name("apiDriver")
}
```

## 配置

只有 `addr` 必填；配了它 server bean 才存在。没有 `enabled` 开关。`http` 和 `ws` 的 `name` 每个实例必须不同：goframe 按 name 索引 `*ghttp.Server`，同名即同一个 server。

### `spring.goframe-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-http.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | server 名 |

### `spring.goframe-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-grpc.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | 服务名 |

### `spring.goframe-tcp.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-tcp.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | server 名 |

### `spring.goframe-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.goframe-ws.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `goframe` | server 名 |

## 生命周期

`http`/`ws`/`grpc` 在就绪信号后调用 goframe 非阻塞的 `Start()`，`Stop` 时 `Shutdown()`/`Stop()`；
`tcp` 把 goframe 阻塞的 `Run()` 放在 goroutine 里，`Stop` 时关闭监听器。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`http/example-basic`](http/example-basic/) | 两个 HTTP 实例；两种 Driver 形态（追加式与替换式）、Driver bean 注入、响应信封中间件、类型化 handler、错误状态码，以及停机后端口关闭 |
| [`http/example-tls`](http/example-tls/) | 替换式 Driver 只提供 TLS（`EnableHTTPS` / `SetHTTPSAddr` / `SetTLSConfig`）；启动时生成证书；断言可信客户端成功、明文请求被拒绝、信任错误 CA 的客户端握手失败 |
| [`http/example-validation`](http/example-validation/) | 类型化 handler 的 `v` 标签校验：缺少必填字段与非整数值都在进入 handler 前返回 400，合法请求返回 200，handler 调用计数证明先后顺序 |
| [`http/example-observability`](http/example-observability/) | ghttp 内置的请求指标与链路追踪；otelmetric provider 配 Prometheus exporter 提供 `/metrics`，自测抓取并断言路由的 `http_server_request_total`，stdout exporter 打印 `/hello` 服务端 span |
| [`grpc/example-basic`](grpc/example-basic/) | 两个 gRPC 实例；替换式 Driver 加原生 unary 拦截器、追加式 Driver、注入配置 bean、业务错误状态码，以及停机后端口关闭 |
| [`grpc/example-naming-etcd`](grpc/example-naming-etcd/) | 两个 gRPC 实例以同一服务名注册进 etcd；按名调用的客户端两个实例都命中，停机时反注册（需要 docker：etcd） |
| [`grpc/example-stream`](grpc/example-stream/) | 一个 gRPC 服务，含服务端流与双向流 RPC；追加式 Driver 在 `Server.GRPC()` 上注册，客户端按序收到 `Count(5)`、经 `Talk` 回显文本，停机后监听器关闭 |
| [`tcp/example-basic`](tcp/example-basic/) | 原生 TCP Driver 的行处理函数：同一连接两行回声，以及业务错误回复 |
| [`ws/example-basic`](ws/example-basic/) | WebSocket Driver：同一连接两个文本帧往返 |

每个都是独立模块，带 `check.sh`（走 `scripts/smoke/lib.sh`）、`conf/app.properties` 和一对
README。全部在 `gs.RunSmoke` 内自断言；只有 etcd 命名示例需要 docker。

## 需要知道的边界

- **`http` 与 `ws` 的 `name` 是进程级键。** goframe 把所有 `*ghttp.Server` 放在同一个按名索引的
  注册表里，因此两个 `http`/`ws` 条目同名就是同一个 server，跨两个子包也一样。每个实例都要给
  不同的 `name`。
- **响应信封归应用。** starter 不做任何包装：handler 返回裸 body、类型化 handler 结果，还是错误
  信封，取决于 Driver 挂载的中间件（示例里是 `ghttp.MiddlewareHandlerResponse`）。
- **`driver` 键留空只在 `DefaultDriver` 唯一时无歧义。** 内置 Driver 无条件注册。应用一旦贡献了
  自己的 Driver bean，每个条目都必须写明用哪个 bean；留空会因歧义报错。
- **不内置服务注册。** `grpcx`/`ghttp` 在构造 server 时快照 `gsvc` 的注册表；要注册就须在构造前调用
  `gsvc.SetRegistry`。没有注册表时，`grpcx` 会为客户端装上 goframe 的 file resolver，但不注册任何服务。
- **原生 TCP 停机只关闭监听器。** `gtcp.Server.Close` 停止 accept；已建立的连接保持打开，直到
  handler 返回并关闭它持有的 `*gtcp.Conn`。

## 哪些东西归应用

恢复、CORS、鉴权、健康路由、治理、glog 桥接以及 gsvc/etcd 注册都不内置。ghttp 自带的链路追踪
与请求指标中间件总是安装，但在装好全局 OTel/gmetric provider 之前不导出任何东西（见
`http/example-observability`）。其他中间件在 Driver 里自己加；需要服务发现时在 server 构造之前
原生调用 `gsvc.SetRegistry`（ghttp/grpcx 在构造时快照它）。
