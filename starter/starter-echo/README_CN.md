# starter-echo

[English](README.md) | [中文](README_CN.md)

`starter-echo` 把 Echo 引擎接到 Go-Spring 的 server 生命周期上。它是 component 而不是叶子
starter：不声明 `init()`、不注册 bean、不带任何中间件。应用用 `StarterEcho.NewServer` 构造
server，传入挂载路由的 `RouterRegister`，然后自己把结果导出为 `gs.Server`。

```go
import StarterEcho "go-spring.org/starter-echo"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.echo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.echo.server.addr"))
}

// NewServer 从 ${spring.echo.server} 构造 server 并挂载路由。
func NewServer(cfg StarterEcho.Config) (*StarterEcho.Server, error) {
	return StarterEcho.NewServer(cfg, routes)
}

// routes 拥有整个引擎：先挂应用自己的中间件，再注册路由。
func routes(e *echo.Echo) {
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Response().Header().Set("X-App", "go-spring")
			return next(c)
		}
	})
	e.GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.echo.server.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.echo.server.read-timeout` | `5s` | HTTP 读超时（同时约束请求头读取） |
| `spring.echo.server.write-timeout` | `5s` | HTTP 写超时 |
| `spring.echo.server.idle-timeout` | `60s` | 空闲 keep-alive 超时 |
| `spring.echo.server.tls.enabled` | `false` | 是否以 HTTPS 提供服务 |
| `spring.echo.server.tls.cert-file` | | 服务端证书 |
| `spring.echo.server.tls.key-file` | | 服务端私钥 |
| `spring.echo.server.tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

## 生命周期

`Run` 立即绑定监听器（端口冲突在启动期就失败），收到就绪信号后开始服务； `Stop` 通过 `http.Server.Shutdown` 排空在途请求。

## 哪些东西归应用

恢复、链路追踪、指标、请求 ID、CORS、压缩、安全响应头、健康路由、治理（限流、放火）都不内置。
需要的话在 `RouterRegister` 里自己加，或者用 `starter-http-server` 的中间件套件。
