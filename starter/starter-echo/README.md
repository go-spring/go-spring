# starter-echo

[English](README.md) | [中文](README_CN.md)

`starter-echo` turns each `${spring.echo.<name>}` entry into one Echo server bean exported as a
`gs.Server`. The starter mounts no routes and no middleware: a `Driver` owns the whole
assembly, routes included. The bundled `DefaultDriver` is the standard assembly (a bare
engine in an `http.Server`); the application provides its own `Driver` bean when it wants
routes, middleware or engine tuning.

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

## Configuration

Per instance, under `spring.echo.<name>`:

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
  and middleware on `Server.Echo()`.
- **Replace**: build the engine and the `http.Server` your own way and return them through
  `StarterEcho.NewServer(engine, httpServer, tlsConfig)`.

## Lifecycle

`Run` binds the listener immediately (a port conflict fails at startup) and serves after
the readiness signal; `Stop` drains in-flight requests through `http.Server.Shutdown`.

## What stays with the application

Recovery, tracing, metrics, request IDs, CORS, compression, security headers, health
routes and governance are not built in. Add them in your Driver.
