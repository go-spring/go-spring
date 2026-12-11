# starter-echo

[English](README.md) | [中文](README_CN.md)

`starter-echo` 把每个 `${spring.echo.<name>}` 条目变成一个 Echo server bean，并导出为 `gs.Server`。
starter 不挂任何路由和中间件：整个装配（含路由）归 `Driver`。内置的 `DefaultDriver` 是标准装配
（裸引擎包进 `http.Server`）；应用需要路由、中间件或引擎定制时，提供自己的 `Driver` bean。

```go
import StarterEcho "go-spring.org/starter-echo"

type apiDriver struct{ StarterEcho.DefaultDriver }

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	return svr, nil
}

func init() {
	gs.Provide(func() StarterEcho.Driver { return apiDriver{} }).Name("apiDriver")
}
```

```properties
spring.echo.api.addr=:8000
spring.echo.api.driver=apiDriver
```

## 配置

按实例，前缀 `spring.echo.<name>`：

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `addr` | —（必填） | 监听地址；不配置则该实例不存在 |
| `read-timeout` | `5s` | HTTP 读超时（同时约束请求头读取） |
| `write-timeout` | `5s` | HTTP 写超时 |
| `idle-timeout` | `60s` | 空闲 keep-alive 超时 |
| `tls.enabled` | `false` | 是否以 HTTPS 提供服务 |
| `tls.cert-file` | | 服务端证书 |
| `tls.key-file` | | 服务端私钥 |
| `tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再在 `Server.Echo()` 上挂路由和中间件。
- **替换**：自己构建引擎和 `http.Server`，通过 `StarterEcho.NewServer(engine, httpServer, tlsConfig)` 返回。

## 生命周期

`Run` 立即绑定监听器（端口冲突在启动期就失败），收到就绪信号后开始服务； `Stop` 通过 `http.Server.Shutdown` 排空在途请求。

## 哪些东西归应用

恢复、链路追踪、指标、请求 ID、CORS、压缩、安全响应头、健康路由、治理（限流、放火）都不内置。
需要的话在自己的 Driver 里加。
