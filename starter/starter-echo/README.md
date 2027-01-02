# starter-echo

[English](README.md) | [中文](README_CN.md)

Runs Echo inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application's
`Server` bean builds each server and mounts its routes and middleware. Design notes live in
the package docs (`go doc go-spring.org/starter-echo`).

## Quick start

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	instance, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.Echo.GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	return instance, nil
}

func init() {
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}
```

```properties
spring.echo.api.addr=127.0.0.1:8000
```

## Configuration

### `spring.echo.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.echo.<name>.addr` | — (required) | listen address; an entry with an empty addr fails at bind (`expr:"$ != ''"`) |
| `spring.echo.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.echo.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.echo.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.echo.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.echo.<name>.tls.cert-file` | | server certificate |
| `spring.echo.<name>.tls.key-file` | | server private key |
| `spring.echo.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

The starter builds a bare `echo.New()` engine: it registers no route and installs no middleware,
not even recovery. Everything the engine serves is the application's.

## Building the server

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.echo.<name>` requires exactly one `Server` bean, named
`<name>`; an entry without one fails construction. There is no selection key. The bundled
`NewInstance` — the standard assembly of a bare engine, an `http.Server` configured from
`Config` and TLS — is not registered as a bean; an application's `Server` bean calls it
inside `Build` and mounts routes on what comes back. Because `Server` is a bean type, it
injects whatever the routes need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then mount routes, middleware and engine
  tuning on `Instance.Echo`. This is the quick-start shape.
- **REPLACE.** Build the `Instance` your own way — your own `echo.Echo`, your own
  `*http.Server`, a wrapped listener — and return it from your `Server` bean. You own what
  the standard assembly would have done; the lifecycle stays with the starter (`Run` binds
  before the ready signal, `Stop` drains).

Per-server differences live in `Config`; a server with different routes is a different
`Server` bean. Never branch on `name` inside a `Server` bean —
`scripts/check-driver-name.sh` rejects it.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | the simplest shape: one server, one `Server` bean, two routes |
| [`examples/middleware`](examples/middleware/) | the application's own middleware chain — recovery, request ID, access log and CORS, all hand-written, since the starter ships none |
| [`examples/tls`](examples/tls/) | mutual TLS from configuration alone: the entry's `tls` block, with `ca-file` requiring client certificates; certificates are generated at startup, and a client without one is rejected |
| [`examples/multi-server-shared-routes`](examples/multi-server-shared-routes/) | two servers with the same routes: one server type registered under both entry names, since the bean must carry the entry's name; `api` and `admin` differ only in `addr` |
| [`examples/multi-server-different-routes`](examples/multi-server-different-routes/) | two servers with different routes, each built by the server bean that carries its own name; a bean only ever serves the entry it is named after |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `c.Bind` with `json` / `query` tags and a validator the application installs on the engine, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; the application's HTTP instrumentation is a middleware chain on the engine: custom span naming, the `otelhttp` middleware and the `traceparent` response header (see the example's main.go) |
| [`examples/stream`](examples/stream/) | server-sent events written and flushed per event, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, with one `router.Mount` call from `starter-echo/router` as the only framework-specific code; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or an error from the `Server` fails at construction. `Run` binds
the listener immediately — a port conflict fails at startup — and serves after the readiness
signal. `Stop` drains in-flight requests through `http.Server.Shutdown`, so the listener is
released when the server stops.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, request IDs, CORS, compression, security headers,
  health routes and governance belong to the application's `Server`, which means them; `echo.New()`
  is the bare engine, so nothing is logged or recovered unless the application mounts it.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **`ca-file` means mTLS.** Setting it requires and verifies client certificates; leave it empty
  for plain TLS.
- **Timeouts are server-wide.** They are properties of the listener the standard assembly owns;
  a server that replaces the assembly owns them.
