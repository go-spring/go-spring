# starter-kratos

[English](README.md) | [中文](README_CN.md)


`starter-kratos` 把每个 `${spring.kratos.<name>}` 条目变成一个 kratos server bean，并导出为 `gs.Server`。
每个子包是独立的 starter，有自己的键族、Config 和 `Driver`；starter 不挂路由、不注册服务——整个装配归 `Driver`。
内置的 `DefaultDriver` 是标准装配：按条目配置构建的裸原生 server。

| 子包 | 键族 | 原生 server | 追加式 | 替换式 |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | 在 `Server.GRPC()` 上注册服务 | `Config.ServerOptions` + 应用的 `kratos.Option` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | 在 `Server.HTTP()` 上注册服务 | `Config.ServerOptions` + 应用的 `kratos.Option` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | 在 `Server.WS()` 上注册服务 | `Config.ServerOptions` + 应用的 `kratos.Option` |

kratos 的几种传输实际上是彼此独立的 server（各有监听和端口）；按需选子包。

实例的 `driver` 键指定装配它的 `Driver` bean（`spring.<键族>.<name>.driver`）。

```go
import StarterKratosHTTP "go-spring.org/starter-kratos/http"

type apiDriver struct {
	StarterKratosHTTP "go-spring.org/starter-kratos/http".DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP "go-spring.org/starter-kratos/http".Config) (*StarterKratosHTTP "go-spring.org/starter-kratos/http".Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.HTTP().HandlePrefix("/hello", hello)
	return svr, nil
}

func init() {
	gs.Provide(func() StarterKratosHTTP "go-spring.org/starter-kratos/http".Driver { return apiDriver{} }).Name("apiDriver")
}
```

## 配置

只有 `addr` 必填；配了它 server bean 才存在。没有 `enabled` 开关。

### `spring.kratos-http.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kratos-http.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `kratos-http` | kratos app 名 |
| `network` | | 监听网络；留空用 kratos 默认 |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-grpc.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kratos-grpc.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `kratos-grpc` | kratos app 名 |
| `network` | | 监听网络；留空用 kratos 默认 |
| `timeout` | `1s` | transport 单请求超时 |

### `spring.kratos-ws.<name>`

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.kratos-ws.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址 |
| `name` | `kratos-ws` | kratos app 名 |
| `network` | | 监听网络；留空用传输层默认 |
| `path` | `/` | WebSocket 升级路径 |

WebSocket 帧在两个方向上都是对称的二进制格式：
`<4 字节小端 uint32 消息类型><JSON payload>`；为什么用二进制模式、为什么 kratos-transport 锁定
`v1.3.1`，见 `ws/server.go`。

## 生命周期

非法地址在构造期失败。

## 哪些东西归应用

恢复、链路追踪、指标、访问日志、请求 ID、kratos 日志桥、服务注册（etcd 或任何
`registry.Registrar`）和治理都不内置。需要的话在 Driver 里传 `kratos.Option`，或者在
Driver 里直接设到 transport server 上。
