# starter-hertz

[English](README.md) | [中文](README_CN.md)

`starter-hertz` turns each `${spring.hertz.<name>}` entry into one Hertz server bean exported as a
`gs.Server`. The starter mounts no routes and no middleware: a `Driver` owns the whole
assembly, routes included. The bundled `DefaultDriver` is the standard assembly (a bare
engine built from the entry's config); the application provides its own `Driver` bean when it wants
routes, middleware or engine tuning.

```go
import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	StarterHertz "go-spring.org/starter-hertz"
)

type apiDriver struct{ StarterHertz.DefaultDriver }

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "pong") })
	return svr, nil
}

func init() {
	gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("apiDriver")
}
```

```properties
spring.hertz.api.addr=:8000
spring.hertz.api.driver=apiDriver
```

## Configuration

Per instance, under `spring.hertz.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address; the instance does not exist without it |
| `read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `write-timeout` | `5s` | HTTP write timeout |
| `idle-timeout` | `60s` | Idle keep-alive timeout |
| `tls.enabled` | `false` | Serve HTTPS |
| `tls.cert-file` | | Server certificate |
| `tls.key-file` | | Server private key |
| `tls.ca-file` | | Trusted client CA; when set, client certificates are required (mTLS) |

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then mount routes
  and middleware on `Server.Hertz()`.
- **Replace**: build the engine with your own hertz options and return it through
  `StarterHertz.NewServer(engine)`.

## Lifecycle

`Run` starts the Hertz engine after the readiness signal (the engine owns its listener, so
a port conflict surfaces there); `Stop` calls the engine's context-aware `Shutdown`.

## What stays with the application

Recovery, tracing, metrics, request IDs, CORS, compression, security headers, health
routes and governance are not built in. Add them in your Driver.
