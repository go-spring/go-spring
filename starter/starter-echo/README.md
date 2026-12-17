# starter-echo

[English](README.md) | [中文](README_CN.md)

Runs Echo inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application's
`Driver` bean builds each server and mounts its routes and middleware. Design notes live in
the package docs (`go doc go-spring.org/starter-echo`).

## Quick start

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	s, err := StarterEcho.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	return s, nil
}

func init() {
	gs.Provide(func() StarterEcho.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.echo.api.addr=127.0.0.1:8000
spring.echo.api.driver=api
```

## Configuration

### `spring.echo` — the family

| Key | Default | Description |
| --- | --- | --- |
| `spring.echo.default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses. Set it once in a baseline instead of on every entry |

### `spring.echo.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.echo.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.echo.<name>.driver` | `spring.echo.default-driver` | name of the `Driver` bean that assembles this server. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one, an ambiguity error once the application contributes its own |
| `spring.echo.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.echo.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.echo.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.echo.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.echo.<name>.tls.cert-file` | | server certificate |
| `spring.echo.<name>.tls.key-file` | | server private key |
| `spring.echo.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

## Building the server

`Driver` is the only code seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve. The starter registers the bundled `DefaultDriver` — the standard assembly
of a bare engine, an `http.Server` configured from `Config` and TLS — unconditionally, and
it mounts no route. An application contributes its own `Driver` bean and the entry's
`driver` key selects it. Because the driver is a bean, it injects whatever the routes need.

Two customization shapes:

- **ADD to the default.** Call `DefaultDriver{}.CreateServer` (or embed `DefaultDriver`),
  then mount routes, middleware and engine tuning on the live engine `Server.Echo()`
  returns. This is the quick-start shape.
- **REPLACE.** Build the `Server` your own way — your own `echo.Echo`, your own
  `*http.Server`, a wrapped listener — then wrap them with `NewServer`. You own what the
  standard assembly would have
  done, including the lifecycle contract: `Run` binds before the ready signal, `Stop`
  drains.

Per-server differences live in `Config`; a server with different routes is a different
`Driver` bean. Never branch on `name` inside a driver — `scripts/check-driver-name.sh`
rejects it.

One thing a server cannot do that a client can: run usefully on the bundled default. An
entry that resolves to `DefaultDriver` comes up with no route (every path answers 404). It
is visible, not silent, and it is what an entry with an empty `driver` and no driver of
its own gets.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | one server: a `Driver` bean that calls the default assembly, then mounts routes and the application's own middleware on `Server.Echo()` |
| [`examples/middleware`](examples/middleware/) | one server with a middleware chain the application wrote itself — recovery, request ID, access log and CORS; shows that the starter ships none of them, recovery included |
| [`examples/tls`](examples/tls/) | one server over mutual TLS configured through `spring.echo.tls.tls`; certificates are generated at startup, a client without one is rejected and a plaintext request never reaches the route |
| [`examples/multi-server-default-driver`](examples/multi-server-default-driver/) | TWO servers built by one `Driver` bean, selected once by `spring.echo.default-driver`; neither entry writes a `driver` key |
| [`examples/multi-server-named-driver`](examples/multi-server-named-driver/) | TWO servers, each selecting its own named `Driver` via `driver`; selection is explicit config, so neither instance can pick up the other's routes |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `c.Bind` with `json` / `query` tags and a validator the application installs on the engine, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; the application's line is one `otelhttp` middleware on the engine, and the README says why echo can mount it there |
| [`examples/stream`](examples/stream/) | server-sent events written and flushed per event, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, with a ~40-line echo adapter as the only framework-specific code; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or an error from the `Driver` fails at construction. `Run` binds
the listener immediately — a port conflict fails at startup — and serves after the readiness
signal. `Stop` drains in-flight requests through `http.Server.Shutdown`, so the listener is
released when the server stops.

## Limits worth knowing

- **The engine is bare.** Recovery, tracing, metrics, request IDs, CORS, compression,
  security headers, health routes and governance are not built in. Add them in your
  `Driver`.
- **Timeouts are server-wide.** They are properties of the listener the standard assembly
  owns, so there is no per-route override — a driver that replaces the assembly owns them.
