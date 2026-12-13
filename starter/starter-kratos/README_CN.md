# starter-kratos

[English](README.md) | [中文](README_CN.md)

`starter-kratos` 把每个 `${spring.kratos-<proto>.<name>}` 条目变成一个导出的 `gs.Server` 的 kratos
server bean。每个子包是独立的 starter,有自己的键族与 Config:starter 拥有 server 生命周期,并构建
原生 transport 与 `kratos.App`;应用提供一个 `RegisterFunc` bean,在原生对象上注册自己的路由/服务。
三个子包还都提供 `OptionsFunc`,返回 `[]kratos.Option`,在构造时追加到 `kratos.App`。没有
`RegisterFunc` bean 就不会创建 server。

| 子包 | 键族 | 原生 server | `RegisterFunc` 访问器 | `OptionsFunc` |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `s.GRPC()` | `[]kratos.Option` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `s.HTTP()` | `[]kratos.Option` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `s.WS()` | `[]kratos.Option` |

kratos 的几种传输实际上是彼此独立的 server(各有监听和端口);按需选子包。同一子包类型的一个
`RegisterFunc` bean 服务该族所有实例;各实例行为不同时按传入的 `name` 派发。实例的
`register-func` 键指定用哪个 bean;留空表示唯一的那个。

```go
import StarterKratosHTTP "go-spring.org/starter-kratos/http"

func init() {
	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(name string, s *StarterKratosHTTP.Server) error {
			s.HTTP().HandlePrefix("/hello", hello)
			return nil
		}
	})
}
```

```properties
spring.kratos-http.api.addr=:8000
```

## 配置

只有 `addr` 必填;配了它且存在 `RegisterFunc` bean,server bean 才存在。没有 `enabled` 开关。

### `spring.kratos-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例注册路由/服务的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `kratos-http` | kratos app 名 |
| `network` | | 监听网络;留空用 kratos 默认 |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例注册服务的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `kratos-grpc` | kratos app 名 |
| `network` | | 监听网络;留空用 kratos 默认 |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例注册 handler 的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址 |
| `name` | `kratos-ws` | kratos app 名 |
| `network` | | 监听网络;留空用传输层默认 |
| `path` | `/` | WebSocket 升级路径 |

WebSocket 帧在两个方向上都是对称的二进制格式:
`<4 字节小端 uint32 消息类型><JSON payload>`;为什么用二进制模式、为什么 kratos-transport 锁定
`v1.3.1`,见 `ws/server.go`。

## 注册路由与服务

`RegisterFunc` 拿到活的 `*Server`,通过访问器在原生 transport 上注册:服务挂 `s.GRPC()`,
路由/服务挂 `s.HTTP()`,消息 handler 挂 `s.WS()`。`Config` 派生的 transport 选项(地址、网络、
超时、路径)已应用,仍由 starter 拥有。

必须在 `kratos.App` 构建时存在的选项——`kratos.Registrar`、全局中间件等——归 `OptionsFunc`,
不属于 `RegisterFunc`。starter 注册一个空操作的默认实现;同类型的应用 bean 会替换它
(`OnMissingBean`):

```go
gs.Provide(func() StarterKratosGRPC.OptionsFunc {
	return func(c StarterKratosGRPC.Config) ([]kratos.Option, error) {
		return []kratos.Option{kratos.Registrar(reg)}, nil
	}
})
```

`OptionsFunc` 返回错误会中断构造。

## 生命周期

`NewServer` 构建原生 transport 与 `kratos.App`(含 `OptionsFunc` 的选项)。`Run` 在就绪信号后
启动 `app.Run()`;`Stop` 通知 `Run`,`Run` 再用 `app.Stop()` 拆除 App。

## 归应用负责的部分

恢复、链路追踪、指标、访问日志、请求 ID、kratos 日志桥、服务注册(etcd 或任何
`registry.Registrar`)和治理都不内置。app 级选项在 `OptionsFunc` 里以 `kratos.Option` 传入;
路由/服务以及 transport 上的设置在 `RegisterFunc` 里挂。
