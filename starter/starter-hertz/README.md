# starter-hertz

[English](README.md) | [中文](README_CN.md)

`starter-hertz` turns each `${spring.hertz.<name>}` entry into one Hertz server bean exported as a
`gs.Server`. The starter owns the server lifecycle (listener, timeouts, TLS) and builds the
standard assembly; the application supplies a `RegisterFunc` bean that mounts its routes and
middleware on the engine.

```go
import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(name string, s *StarterHertz.Server) error {
			s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "pong") })
			return nil
		}
	})
}
```

```properties
spring.hertz.api.addr=:8000
```

A single `RegisterFunc` bean serves every instance; dispatch on the `name` it is handed when
they differ. Without a `RegisterFunc` bean the starter creates no server.

## Configuration

Per instance, under `spring.hertz.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that mounts this instance's routes. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address; the instance does not exist without it |
| `read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `write-timeout` | `5s` | HTTP write timeout |
| `idle-timeout` | `60s` | Idle keep-alive timeout |
| `tls.enabled` | `false` | Serve HTTPS |
| `tls.cert-file` | | Server certificate |
| `tls.key-file` | | Server private key |
| `tls.ca-file` | | Trusted client CA; when set, client certificates are required (mTLS) |

## Registering routes

`RegisterFunc` receives the live `*Server`; mount everything the engine can take — routes,
middleware and per-engine tuning — through `Server.Hertz()`. The listener, timeouts and TLS
stay in `Config`, owned by the starter.

## Lifecycle

`Run` starts the Hertz engine after the readiness signal (the engine owns its listener, so
a port conflict surfaces there); `Stop` calls the engine's context-aware `Shutdown`.

## What stays with the application

Recovery, tracing, metrics, request IDs, CORS, compression, security headers, health
routes and governance are not built in. Add them in your `RegisterFunc`.
