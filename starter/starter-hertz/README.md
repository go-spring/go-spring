# starter-hertz

[English](README.md) | [中文](README_CN.md)

Runs Hertz inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application's
`Server` bean builds each server and mounts its routes and middleware. Design notes live in
the package docs (`go doc go-spring.org/starter-hertz`).

## Quick start

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHertz.Config, runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	instance, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.Hertz.GET("/ping", func(_ context.Context, c *app.RequestContext) error { return c.String(http.StatusOK, "pong") })
	return instance, nil
}

func init() {
	gs.Provide(func() StarterHertz.Server { return apiServer{} }).Name("api")
}
```

```properties
spring.hertz.api.addr=127.0.0.1:8000
```

## Configuration

### `spring.hertz.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.hertz.<name>.addr` | — (required) | listen address; an entry with an empty addr fails at bind (`expr:"$ != ''"`) |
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

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.hertz.<name>` requires exactly one `Server` bean, named
`<name>`; an entry without one fails construction. There is no selection key. The bundled
`NewInstance` — the standard assembly of an engine configured from `Config` (address,
timeouts, TLS) — is not registered as a bean; an application's `Server` bean calls it
inside `Build` and mounts routes on what comes back. Because `Server` is a bean type, it
injects whatever the routes need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then mount routes, middleware and engine
  tuning on `Instance.Hertz`. This is the quick-start shape.
- **REPLACE.** Build the `Instance` your own way — your own `server.Hertz` with the
  `config.Option`s you choose — and return it from your `Server` bean. You own what
  the standard assembly would have done; the lifecycle stays with the starter (`Run` serves
  only after the ready signal, `Stop` drains).

Per-server differences live in `Config`; a server with different routes is a different
`Server` bean. Never branch on `name` inside a `Server` bean —
`scripts/check-driver-name.sh` rejects it.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | the simplest shape: one server, one `Server` bean, two routes |
| [`examples/middleware`](examples/middleware/) | the application's own middleware chain — recovery, request ID, access log and CORS, all hand-written, since the starter ships none; shows engine-level vs group-level `Use`, why the access log must sit outside recovery, and what the engine's own `PanicHandler` already covers |
| [`examples/tls`](examples/tls/) | mutual TLS from configuration alone: the entry's `tls` block, with `ca-file` requiring client certificates; certificates are generated at startup, and a client without one is rejected |
| [`examples/multi-server-shared-routes`](examples/multi-server-shared-routes/) | two servers with the same routes: one server type registered under both entry names, since the bean must carry the entry's name; `api` and `admin` differ only in `addr` |
| [`examples/multi-server-different-routes`](examples/multi-server-different-routes/) | two servers with different routes, each built by the server bean that carries its own name; a bean only ever serves the entry it is named after |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `Bind` then `Validate` with `vd` tags, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; the application's HTTP instrumentation is `otelhttp.NewHandler` wrapped by `adaptor.HertzHandler`, the same shape gin and echo use |
| [`examples/stream`](examples/stream/) | server-sent events through `SetBodyStream`: events forwarded as they are produced, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, mounted through a bridge between hertz's request world and the handlers' net/http one — SSE included; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or an error from the `Server` fails at construction. `Run` starts the
engine after the readiness signal, and the engine binds its port there, not at construction.
`Stop` drains in-flight requests through the engine's `Shutdown`, and `Run` then returns nil.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, request IDs, CORS, compression, security headers,
  health routes and governance belong to the application's `Server`, which means them.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **A port conflict is found late, after the readiness signal.** The address is not probed at
  construction; with the default netpoll transport the engine panics out of `Run`, which
  Go-Spring's runtime recovers into a failed startup (the readiness signal has already been
  sent), while with the standard transport `Run` returns the error.
- **Timeouts are engine-wide.** They are construction options of the engine the standard
  assembly builds; a server that builds its own engine owns them.
