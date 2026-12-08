# starter-gin

[English](README.md) | [中文](README_CN.md)

`starter-gin` adapts a Gin engine to the Go-Spring server lifecycle. It is a
component, not a leaf starter: it declares no `init()`, registers no bean and ships no
middleware. The application builds the server with `StarterGin.NewServer`, passing the
`RouterRegister` that mounts its routes, and exports the resulting `gs.Server` itself.

```go
import StarterGin "go-spring.org/starter-gin"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.gin.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.gin.server.addr"))
}

// NewServer builds the server from ${spring.gin.server} and mounts routes.
func NewServer(cfg StarterGin.Config) (*StarterGin.Server, error) {
	return StarterGin.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(e *gin.Engine) {
	e.Use(func(ctx *gin.Context) {
		ctx.Header("X-App", "go-spring")
		ctx.Next()
	})
	e.GET("/ping", func(ctx *gin.Context) { ctx.String(http.StatusOK, "pong") })
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.gin.server.addr` | — (required) | Listen address; the server only starts when it is set |
| `spring.gin.server.read-timeout` | `5s` | HTTP read timeout (also bounds reading request headers) |
| `spring.gin.server.write-timeout` | `5s` | HTTP write timeout |
| `spring.gin.server.idle-timeout` | `60s` | Idle keep-alive timeout |
| `spring.gin.server.tls.enabled` | `false` | Serve HTTPS |
| `spring.gin.server.tls.cert-file` | | Server certificate |
| `spring.gin.server.tls.key-file` | | Server private key |
| `spring.gin.server.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

## Lifecycle

`Run` binds the listener immediately (a port conflict fails startup) and serves after the readiness signal; `Stop` drains in-flight requests with `http.Server.Shutdown`.

## What lives in the application

Recovery, tracing, metrics, request IDs, CORS, compression, security headers, health
routes and governance (rate limiting, fault injection) are not built in. Add them in the
`RouterRegister`, or run the engine behind `starter-http-server`'s middleware kit when you
need the framework-neutral versions.
