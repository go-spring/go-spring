# starter-hertz

[English](README.md) | [中文](README_CN.md)

Runs Hertz inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application's
`Driver` bean builds each server and mounts its routes and middleware. Design notes live in
the package docs (`go doc go-spring.org/starter-hertz`).

## Quick start

```go
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	s, err := StarterHertz.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) error { return c.String(http.StatusOK, "pong") })
	return s, nil
}

func init() {
	gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.hertz.api.addr=127.0.0.1:8000
spring.hertz.api.driver=api
```

## Configuration

### `spring.hertz` — the family

| Key | Default | Description |
| --- | --- | --- |
| `spring.hertz.default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses. Set it once in a baseline instead of on every entry |

### `spring.hertz.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.hertz.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.hertz.<name>.driver` | `spring.hertz.default-driver` | name of the `Driver` bean that assembles this server. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one, an ambiguity error once the application contributes its own |
| `spring.hertz.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.hertz.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.hertz.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.hertz.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.hertz.<name>.tls.cert-file` | | server certificate |
| `spring.hertz.<name>.tls.key-file` | | server private key |
| `spring.hertz.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

The starter builds a bare engine: it registers no route and installs no middleware, not even
recovery. Everything the engine serves is the application's.

## Building the server

`Driver` is the only code seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve. The starter registers the bundled `DefaultDriver` — the standard assembly
of a bare engine configured from `Config` (address, timeouts, TLS) — unconditionally, and
it mounts no route. An application contributes its own `Driver` bean and the entry's
`driver` key selects it. Because the driver is a bean, it injects whatever the routes need.

Two customization shapes:

- **ADD to the default.** Call `DefaultDriver{}.CreateServer` (or embed `DefaultDriver`),
  then mount routes, middleware and engine tuning on the live engine `Server.Hertz()`
  returns. This is the quick-start shape.
- **REPLACE.** Build the `Server` your own way — your own `server.Hertz` with the
  `config.Option`s you choose, a wrapped transport — then wrap the engine with `NewServer`. You own what the standard assembly
  would have done, including the lifecycle contract: `Run` serves only after the ready signal,
  `Stop` drains.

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
| [`examples/middleware`](examples/middleware/) | the application's own middleware chain — recovery, request ID, access log and CORS, all hand-written, since the starter ships none; shows engine-level vs group-level `Use`, why the access log must sit outside recovery, and what the engine's own `PanicHandler` already covers |
| [`examples/tls`](examples/tls/) | mutual TLS from configuration alone: the entry's `tls` block, with `ca-file` requiring client certificates; certificates are generated at startup, and a client without one is rejected |
| [`examples/multi-server-default-driver`](examples/multi-server-default-driver/) | the family-level shape: two servers built by ONE `Driver` named once in `spring.hertz.default-driver`; same routes on both, since a driver never branches on the name — `api` and `admin` differ only in `addr`; no `driver` keys |
| [`examples/multi-server-named-driver`](examples/multi-server-named-driver/) | the per-server shape: two servers with different routes, each built by its own named `Driver` via `driver`; shows why explicit selection keeps one instance from picking up another's routes |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `BindAndValidate` with `vd` tags, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; hertz is not a net/http server, so the application's line is a hand-written middleware against the OTel globals, emitting the same span and `http.server.request.duration` series `otelhttp` would |
| [`examples/stream`](examples/stream/) | server-sent events through `SetBodyStream`: events forwarded as they are produced, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, mounted through a bridge between hertz's request world and the handlers' net/http one — SSE included; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or an error from the `Driver` fails at construction. `Run` starts the
engine after the readiness signal, and the engine binds its port there, not at construction.
`Stop` drains in-flight requests through the engine's `Shutdown`, and `Run` then returns nil.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, request IDs, CORS, compression, security headers,
  health routes and governance belong to the application's `Driver`, which means them.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **A port conflict is found late, and as a panic.** The address is not probed at construction;
  an address the engine cannot listen on is reported by a panic out of `Run`, which Go-Spring's
  runtime recovers into a failed startup.
- **Timeouts are engine-wide.** They are construction options of the engine the standard
  assembly builds; a driver that builds its own engine owns them.
