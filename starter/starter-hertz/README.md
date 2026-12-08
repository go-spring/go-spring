# starter-hertz

[English](README.md) | [中文](README_CN.md)

`starter-hertz` adapts a Hertz engine to the Go-Spring server lifecycle. It is a
component, not a leaf starter: it declares no `init()`, registers no bean and ships no
middleware. The application builds the server with `StarterHertz.NewServer`, passing the
`RouterRegister` that mounts its routes, and exports the resulting `gs.Server` itself.

```go
import StarterHertz "go-spring.org/starter-hertz"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.hertz.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.hertz.server.addr"))
}

// NewServer builds the server from ${spring.hertz.server} and mounts routes.
func NewServer(cfg StarterHertz.Config) (*StarterHertz.Server, error) {
	return StarterHertz.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(e *server.Hertz) {
	e.Use(func(ctx context.Context, c *app.RequestContext) {
		c.Header("X-App", "go-spring")
		c.Next(ctx)
	})
	e.GET("/ping", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "pong") })
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.hertz.server.addr` | — (required) | Listen address; the server only starts when it is set |
| `spring.hertz.server.read-timeout` | `5s` | HTTP read timeout (also bounds reading request headers) |
| `spring.hertz.server.write-timeout` | `5s` | HTTP write timeout |
| `spring.hertz.server.idle-timeout` | `60s` | Idle keep-alive timeout |
| `spring.hertz.server.tls.enabled` | `false` | Serve HTTPS |
| `spring.hertz.server.tls.cert-file` | | Server certificate |
| `spring.hertz.server.tls.key-file` | | Server private key |
| `spring.hertz.server.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

## Lifecycle

`Run` starts the Hertz engine after the readiness signal; the engine owns its listener, so a port conflict surfaces there; `Stop` calls the engine's context-aware `Shutdown`.

## What lives in the application

Recovery, tracing, metrics, request IDs, CORS, compression, security headers, health
routes and governance (rate limiting, fault injection) are not built in. Add them in the
`RouterRegister`, or run the engine behind `starter-http-server`'s middleware kit when you
need the framework-neutral versions.
