# starter-gin

[English](README.md) | [中文](README_CN.md)

Runs Gin inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application's
`Driver` bean builds each server and mounts its routes and middleware. Design notes live in
the package docs (`go doc go-spring.org/starter-gin`).

## Quick start

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	s, err := StarterGin.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.Engine().GET("/ping", func(c *gin.Context) { return c.String(http.StatusOK, "pong") })
	return s, nil
}

func init() {
	gs.Provide(func() StarterGin.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.gin.api.addr=127.0.0.1:8000
spring.gin.api.driver=api
```

## Configuration

### `spring.gin` — the family

| Key | Default | Description |
| --- | --- | --- |
| `spring.gin.default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses. Set it once in a baseline instead of on every entry |

### `spring.gin.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.gin.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.gin.<name>.driver` | `spring.gin.default-driver` | name of the `Driver` bean that assembles this server. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one, an ambiguity error once the application contributes its own |
| `spring.gin.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.gin.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.gin.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.gin.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.gin.<name>.tls.cert-file` | | server certificate |
| `spring.gin.<name>.tls.key-file` | | server private key |
| `spring.gin.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

The starter builds a bare `gin.New()` engine: it registers no route and installs no middleware,
not even recovery. Everything the engine serves is the application's.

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
  then mount routes, middleware and engine tuning on the live engine `Server.Engine()`
  returns. This is the quick-start shape.
- **REPLACE.** Build the `Server` your own way — your own `gin.Engine`, your own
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
| [`examples/basic`](examples/basic/) | the simplest shape: one server, one `Driver` bean, two routes |
| [`examples/middleware`](examples/middleware/) | the application's own middleware chain — recovery, request ID, access log and CORS, all hand-written, since the starter ships none; shows engine-level vs group-level `Use` and why the access log must sit outside recovery |
| [`examples/tls`](examples/tls/) | mutual TLS from configuration alone: the entry's `tls` block, with `ca-file` requiring client certificates; certificates are generated at startup, and a client without one is rejected |
| [`examples/multi-server-default-driver`](examples/multi-server-default-driver/) | the family-level shape: two servers built by ONE `Driver` named once in `spring.gin.default-driver`; same routes on both, since a driver never branches on the name — `api` and `admin` differ only in `addr`; no `driver` keys |
| [`examples/multi-server-named-driver`](examples/multi-server-named-driver/) | the per-server shape: two servers with different routes, each built by its own named `Driver` via `driver`; shows why explicit selection keeps one instance from picking up another's routes |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `ShouldBindJSON` / `ShouldBindQuery` plus `binding` tags, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; the application's line is the `otelhttp` route wrapper, and the README says why gin wraps the route rather than the engine |
| [`examples/stream`](examples/stream/) | server-sent events with `c.Stream`: events flushed as they are produced, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, with a ~45-line gin adapter as the only framework-specific code; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or an error from the `Driver` fails at construction. `Run` binds
the listener immediately — a port conflict fails at startup — and serves after the readiness
signal. `Stop` drains in-flight requests through `http.Server.Shutdown`, so the listener is
released when the server stops.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, request IDs, CORS, compression, security headers,
  health routes and governance belong to the application's `Driver`, which means them; `gin.New()`
  is the bare engine, so nothing is logged or recovered unless the application mounts it.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **`ca-file` means mTLS.** Setting it requires and verifies client certificates; leave it empty
  for plain TLS.
- **Timeouts are server-wide.** They are properties of the listener the standard assembly owns;
  a driver that replaces the assembly owns them.
