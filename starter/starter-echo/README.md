# starter-echo

[English](README.md) | [中文](README_CN.md)

Runs Echo inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they time out; the application mounts
its routes and middleware on the engine each server hands it. Design notes live in the
package docs (`go doc go-spring.org/starter-echo`).

## Quick start

```go
func init() {
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(name string, s *StarterEcho.Server) error {
			s.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
			return nil
		}
	})
}
```

```properties
spring.echo.api.addr=127.0.0.1:8000
```

## Configuration

### `spring.echo.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.echo.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.echo.<name>.register-func` | — | name of the `RegisterFunc` bean that mounts this server's routes. Empty means the single `RegisterFunc` bean in the container — an error once several are registered |
| `spring.echo.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.echo.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.echo.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.echo.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.echo.<name>.tls.cert-file` | | server certificate |
| `spring.echo.<name>.tls.key-file` | | server private key |
| `spring.echo.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

## Registering routes

`RegisterFunc func(name string, s *Server) error` is the only code seam, and it is required:
a configured server without one fails at startup. It is called once per entry with the
entry's name and the live `*Server`, and the engine it returns from `Server.Echo()` is
mutable — routes, middleware and per-engine tuning all live in the register function. The
listener, timeouts and TLS stay in `Config`, owned by the starter.

```go
gs.Provide(func(repo *Repo) StarterEcho.RegisterFunc {
	return func(name string, s *StarterEcho.Server) error {
		s.Echo().GET("/greet", func(c echo.Context) error { return c.String(200, repo.Greet()) })
		return nil
	}
})
```

The entry's `register-func` key selects the bean; an empty key means the single
`RegisterFunc` bean in the container. Two shapes:

- **One dispatcher.** One bean; every entry omits `register-func` and the function switches
  on `name`.
- **One bean per server.** N named beans; each entry names its own.

The shapes cannot be mixed through the empty key: once more than one `RegisterFunc` bean
exists, an entry that omits `register-func` is an ambiguity error.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | one server: a `RegisterFunc` bean that mounts routes and the application's own middleware on `Server.Echo()` |
| [`examples/middleware`](examples/middleware/) | one server with a middleware chain the application wrote itself — recovery, request ID, access log and CORS; shows that the starter ships none of them, recovery included |
| [`examples/tls`](examples/tls/) | one server over mutual TLS configured through `spring.echo.tls.tls`; certificates are generated at startup, a client without one is rejected and a plaintext request never reaches the route |
| [`examples/multi-server-dispatch`](examples/multi-server-dispatch/) | the centralized shape: TWO servers and a single `RegisterFunc` dispatching on the entry name; same two instances as above, no `register-func` keys |
| [`examples/multi-server-named-register`](examples/multi-server-named-register/) | TWO servers, each selecting its own named `RegisterFunc` via `register-func`; selection is explicit config, so neither instance can pick up the other's routes |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `c.Bind` with `json` / `query` tags and a validator the application installs on the engine, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; the application's line is one `otelhttp` middleware on the engine, and the README says why echo can mount it there |
| [`examples/stream`](examples/stream/) | server-sent events written and flushed per event, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, with a ~40-line echo adapter as the only framework-specific code; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block, an error from `RegisterFunc` or a configured server without a
`RegisterFunc` fails at construction. `Run` binds the listener immediately — a port conflict
fails at startup — and serves after the readiness signal. `Stop` drains in-flight requests
through `http.Server.Shutdown`, so the listener is released when the server stops.

## Limits worth knowing

- **The engine is bare.** Recovery, tracing, metrics, request IDs, CORS, compression,
  security headers, health routes and governance are not built in. Add them in your
  `RegisterFunc`.
- **Timeouts are server-wide.** They are properties of the listener the starter owns, so
  there is no per-route override.
