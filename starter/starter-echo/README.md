# starter-echo

[English](README.md) | [中文](README_CN.md)

`starter-echo` adapts a Echo engine to the Go-Spring server lifecycle. It is a
component, not a leaf starter: it declares no `init()`, registers no bean and ships no
middleware. The application builds the server with `StarterEcho.NewServer`, passing the
`RouterRegister` that mounts its routes, and exports the resulting `gs.Server` itself.

```go
import StarterEcho "go-spring.org/starter-echo"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.echo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.echo.server.addr"))
}

// NewServer builds the server from ${spring.echo.server} and mounts routes.
func NewServer(cfg StarterEcho.Config) (*StarterEcho.Server, error) {
	return StarterEcho.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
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

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.echo.server.addr` | — (required) | Listen address; the server only starts when it is set |
| `spring.echo.server.read-timeout` | `5s` | HTTP read timeout (also bounds reading request headers) |
| `spring.echo.server.write-timeout` | `5s` | HTTP write timeout |
| `spring.echo.server.idle-timeout` | `60s` | Idle keep-alive timeout |
| `spring.echo.server.tls.enabled` | `false` | Serve HTTPS |
| `spring.echo.server.tls.cert-file` | | Server certificate |
| `spring.echo.server.tls.key-file` | | Server private key |
| `spring.echo.server.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

## Lifecycle

`Run` binds the listener immediately (a port conflict fails startup) and serves after the readiness signal; `Stop` drains in-flight requests with `http.Server.Shutdown`.

## What lives in the application

Recovery, tracing, metrics, request IDs, CORS, compression, security headers, health
routes and governance (rate limiting, fault injection) are not built in. Add them in the
`RouterRegister`, or run the engine behind `starter-http-server`'s middleware kit when you
need the framework-neutral versions.
