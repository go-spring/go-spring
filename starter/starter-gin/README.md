# starter-gin

[English](README.md) | [中文](README_CN.md)

Runs Gin inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application's
`Server` bean builds each server and mounts its routes and middleware. Design notes live in
the package docs (`go doc go-spring.org/starter-gin`).

## Quick start

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	instance, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.Engine.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
	return instance, nil
}

func init() {
	gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
}
```

```properties
spring.gin.api.addr=127.0.0.1:8000
```

## Configuration

### `spring.gin.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.gin.<name>.addr` | — (required) | listen address; an entry with an empty addr fails at bind (`expr:"$ != ''"`) |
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

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.gin.<name>` requires exactly one `Server` bean, named
`<name>`; an entry without one fails construction. There is no selection key. The bundled
`NewInstance` — the standard assembly of a bare engine, an `http.Server` configured from
`Config` and TLS — is not registered as a bean; an application's `Server` bean calls it
inside `Build` and mounts routes on what comes back. Because `Server` is a bean type, it
injects whatever the routes need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then mount routes, middleware and engine
  tuning on `Instance.Engine`. This is the quick-start shape.
- **REPLACE.** Build the `Instance` your own way — your own `gin.Engine`, your own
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
| [`examples/middleware`](examples/middleware/) | the application's own middleware chain — recovery, request ID, access log and CORS, all hand-written, since the starter ships none; shows engine-level vs group-level `Use` and why the access log must sit outside recovery |
| [`examples/tls`](examples/tls/) | mutual TLS from configuration alone: the entry's `tls` block, with `ca-file` requiring client certificates; certificates are generated at startup, and a client without one is rejected |
| [`examples/multi-server-shared-routes`](examples/multi-server-shared-routes/) | two servers with the same routes: one server type registered under both entry names, since the bean must carry the entry's name; `api` and `admin` differ only in `addr` |
| [`examples/multi-server-different-routes`](examples/multi-server-different-routes/) | two servers with different routes, each built by the server bean that carries its own name; a bean only ever serves the entry it is named after |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `ShouldBindJSON` / `ShouldBindQuery` plus `binding` tags, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; the application's line is the `otelhttp` route wrapper, and the README says why gin wraps the route rather than the engine |
| [`examples/stream`](examples/stream/) | server-sent events with `c.Stream`: events flushed as they are produced, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, with a ~45-line gin adapter as the only framework-specific code; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or an error from the `Server` fails at construction. `Run` binds
the listener immediately — a port conflict fails at startup — and serves after the readiness
signal. `Stop` drains in-flight requests through `http.Server.Shutdown`, so the listener is
released when the server stops.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, request IDs, CORS, compression, security headers,
  health routes and governance belong to the application's `Server`, which means them; `gin.New()`
  is the bare engine, so nothing is logged or recovered unless the application mounts it.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **`ca-file` means mTLS.** Setting it requires and verifies client certificates; leave it empty
  for plain TLS.
- **Timeouts are server-wide.** They are properties of the listener the standard assembly owns;
  a server that replaces the assembly owns them.
