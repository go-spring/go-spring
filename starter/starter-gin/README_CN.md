# starter-gin

[English](README.md) | [中文](README_CN.md)

`starter-gin` 把 Gin 引擎接到 Go-Spring 的 server 生命周期上。它是 component 而不是叶子
starter：不声明 `init()`、不注册 bean、不带任何中间件。应用用 `StarterGin.NewServer` 构造
server，传入挂载路由的 `RouterRegister`，然后自己把结果导出为 `gs.Server`。

```go
import StarterGin "go-spring.org/starter-gin"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.gin.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.gin.server.addr"))
}

// NewServer 从 ${spring.gin.server} 构造 server 并挂载路由。
func NewServer(cfg StarterGin.Config) (*StarterGin.Server, error) {
	return StarterGin.NewServer(cfg, routes)
}

// routes 拥有整个引擎：先挂应用自己的中间件，再注册路由。
func routes(e *gin.Engine) {
	e.Use(func(ctx *gin.Context) {
		ctx.Header("X-App", "go-spring")
		ctx.Next()
	})
	e.GET("/ping", func(ctx *gin.Context) { ctx.String(http.StatusOK, "pong") })
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.gin.server.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.gin.server.read-timeout` | `5s` | HTTP 读超时（同时约束请求头读取） |
| `spring.gin.server.write-timeout` | `5s` | HTTP 写超时 |
| `spring.gin.server.idle-timeout` | `60s` | 空闲 keep-alive 超时 |
| `spring.gin.server.tls.enabled` | `false` | 是否以 HTTPS 提供服务 |
| `spring.gin.server.tls.cert-file` | | 服务端证书 |
| `spring.gin.server.tls.key-file` | | 服务端私钥 |
| `spring.gin.server.tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

## 生命周期

`Run` 立即绑定监听器（端口冲突在启动期就失败），收到就绪信号后开始服务； `Stop` 通过 `http.Server.Shutdown` 排空在途请求。

## 哪些东西归应用

恢复、链路追踪、指标、请求 ID、CORS、压缩、安全响应头、健康路由、治理（限流、放火）都不内置。
需要的话在 `RouterRegister` 里自己加，或者用 `starter-http-server` 的中间件套件。
