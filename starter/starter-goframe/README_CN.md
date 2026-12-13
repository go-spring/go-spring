# starter-goframe

[English](README.md) | [中文](README_CN.md)

`starter-goframe` 把每个 `${spring.goframe-<proto>.<name>}` 条目变成一个导出的 `gs.Server` 的
goframe server bean。每个子包是独立的 starter,有自己的键族与 Config:starter 拥有 server 生命周期,
并构建原生 server;应用提供一个 `RegisterFunc` bean,在原生对象上挂自己的路由/服务/handler。
只有 `grpc` 子包还提供 `OptionsFunc`,返回 `[]grpc.ServerOption`,在构造时追加到 grpcx server 配置。
没有 `RegisterFunc` bean 就不会创建 server。

| 子包 | 键族 | 原生 server | `RegisterFunc` 访问器 | `OptionsFunc` |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.goframe-grpc.<name>` | `grpcx.GrpcServer` | `s.GRPC()` | `[]grpc.ServerOption` |
| `http` | `spring.goframe-http.<name>` | `ghttp.Server` | `s.HTTP()` | — |
| `tcp` | `spring.goframe-tcp.<name>` | `gtcp.Server` | `s.TCP()` | — |
| `ws` | `spring.goframe-ws.<name>` | `ghttp.Server`(WebSocket) | `s.WS()` | — |

同一子包类型的一个 `RegisterFunc` bean 服务该族所有实例;各实例行为不同时按传入的 `name` 派发。
实例的 `register-func` 键指定用哪个 bean;留空表示唯一的那个。

```go
import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
		return func(name string, s *StarterGoFrameHTTP.Server) error {
			// 响应包装是应用自己的中间件。
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.Middleware(ghttp.MiddlewareHandlerResponse)
				group.ALL("/hello", hello)
			})
			return nil
		}
	})
}
```

```properties
spring.goframe-http.api.addr=:8000
```

## 配置

只有 `addr` 必填;配了它且存在 `RegisterFunc` bean,server bean 才存在。没有 `enabled` 开关。
`http` 和 `ws` 的 `name` 每个实例必须不同:goframe 按 name 索引 `*ghttp.Server`,同名即同一个
server。

### `spring.goframe-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例挂路由的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `goframe` | server 名 |

### `spring.goframe-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例注册服务的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `goframe` | 服务名 |

### `spring.goframe-tcp.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例绑定 handler 的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `goframe` | server 名 |

### `spring.goframe-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例注册 handler 的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `goframe` | server 名 |

## 注册路由与服务

`RegisterFunc` 拿到活的 `*Server`,在原生对象上挂载:路由组和中间件挂 `s.HTTP()`,服务挂
`s.GRPC()`,handler 挂 `s.TCP()`,升级路由挂 `s.WS()`。`Config` 的地址与 name 已应用,仍由
starter 拥有。

对 `grpc`,拦截器以及其他必须在 server 构建时存在的选项归 `OptionsFunc`,不属于
`RegisterFunc`。starter 注册一个空操作的默认实现;同类型的应用 bean 会替换它
(`OnMissingBean`),返回错误会中断构造:

```go
gs.Provide(func() StarterGoFrameGRPC.OptionsFunc {
	return func(c StarterGoFrameGRPC.Config) ([]grpc.ServerOption, error) {
		return []grpc.ServerOption{grpc.ChainUnaryInterceptor(loggingInterceptor)}, nil
	}
})
```

## 生命周期

`http`/`ws`/`grpc` 在就绪信号后调用 goframe 非阻塞的 `Start()`,`Stop` 时 `Shutdown()`/`Stop()`;
`tcp` 把 goframe 阻塞的 `Run()` 放在 goroutine 里,`Stop` 时关闭监听器。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`http/example-basic`](http/example-basic/) | 两个 HTTP 实例由一个按 name 派发的 `RegisterFunc` 服务;响应信封中间件、类型化 handler、错误状态码,以及停机后端口关闭 |
| [`http/example-tls`](http/example-tls/) | 一个只提供 TLS 的 `RegisterFunc`(`EnableHTTPS` / `SetHTTPSAddr` / `SetTLSConfig`);启动时生成证书;断言可信客户端成功、明文请求被拒绝、信任错误 CA 的客户端握手失败 |
| [`http/example-validation`](http/example-validation/) | 类型化 handler 的 `v` 标签校验:缺少必填字段与非整数值都在进入 handler 前返回 400,合法请求返回 200,handler 调用计数证明先后顺序 |
| [`http/example-observability`](http/example-observability/) | ghttp 内置的请求指标与链路追踪;otelmetric provider 配 Prometheus exporter 提供 `/metrics`,自测抓取并断言路由的 `http_server_request_total`,stdout exporter 打印 `/hello` 服务端 span |
| [`grpc/example-basic`](grpc/example-basic/) | 两个 gRPC 实例由一个按 name 派发的 `RegisterFunc` 服务;业务错误状态码,以及停机后端口关闭 |
| [`grpc/example-naming-etcd`](grpc/example-naming-etcd/) | 两个 gRPC 实例以同一服务名注册进 etcd;一个 `RegisterFunc` 按 name 派发,调用方能分辨是哪个实例应答,停机时反注册(需要 docker:etcd) |
| [`grpc/example-stream`](grpc/example-stream/) | 一个 gRPC 服务,含服务端流与双向流 RPC;`RegisterFunc` 在 `Server.GRPC()` 上注册,客户端按序收到 `Count(5)`、经 `Talk` 回显文本,停机后监听器关闭 |
| [`tcp/example-basic`](tcp/example-basic/) | 原生 TCP 的 `RegisterFunc` 行处理函数:同一连接两行回声,以及业务错误回复 |
| [`ws/example-basic`](ws/example-basic/) | WebSocket 的 `RegisterFunc`:同一连接两个文本帧往返 |

每个都是独立模块,带 `check.sh`(走 `scripts/smoke/lib.sh`)、`conf/app.properties` 和一对
README。全部在 `gs.RunSmoke` 内自断言;只有 etcd 命名示例需要 docker。

## 需要知道的边界

- **`http` 与 `ws` 的 `name` 是进程级键。** goframe 把所有 `*ghttp.Server` 放在同一个按名索引的
  注册表里,因此两个 `http`/`ws` 条目同名就是同一个 server,跨两个子包也一样。每个实例都要给
  不同的 `name`。
- **响应信封归应用。** starter 不做任何包装:handler 返回裸 body、类型化 handler 结果,还是错误
  信封,取决于 `RegisterFunc` 挂载的中间件(示例里是 `ghttp.MiddlewareHandlerResponse`)。
- **`register-func` 键留空只在只有一个 `RegisterFunc` bean 时无歧义。** 应用一旦贡献了多个
  bean,每个条目都必须写明用哪个;留空会因歧义报错。
- **不内置服务注册。** `grpcx`/`ghttp` 在构造 server 时快照 `gsvc` 的注册表;要注册就须在构造前
  调用 `gsvc.SetRegistry`。没有注册表时,`grpcx` 会为客户端装上 goframe 的 file resolver,但不
  注册任何服务。
- **原生 TCP 停机只关闭监听器。** `gtcp.Server.Close` 停止 accept;已建立的连接保持打开,直到
  handler 返回并关闭它持有的 `*gtcp.Conn`。

## 哪些东西归应用

恢复、CORS、鉴权、健康路由、治理、glog 桥接以及 gsvc/etcd 注册都不内置。ghttp 自带的链路追踪
与请求指标中间件总是安装,但在装好全局 OTel/gmetric provider 之前不导出任何东西(见
`http/example-observability`)。其他中间件在 `RegisterFunc` 里自己加;grpc 的构造期选项经
`OptionsFunc` 传入(仅 `goframe/grpc`);需要服务发现时在 server 构造之前原生调用
`gsvc.SetRegistry`(ghttp/grpcx 在构造时快照它)。
