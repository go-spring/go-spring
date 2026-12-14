# starter-hertz

[English](README.md) | [中文](README_CN.md)

Runs Hertz inside a Go-Spring application: one `gs.Server` per configured entry. Go-Spring decides
which servers exist, where they listen and how they shut down; the application decides what each
server serves, through a `RegisterFunc` bean that mounts routes and middleware on the engine the
starter hands it. Design notes live in the package docs (`go doc go-spring.org/starter-hertz`).

## Quick start

```go
import StarterHertz "go-spring.org/starter-hertz"

func init() {
	gs.Provide(func(repo *Repo) StarterHertz.RegisterFunc {
		return func(name string, s *StarterHertz.Server) error {
			s.Hertz().GET("/greet", func(_ context.Context, c *app.RequestContext) { c.JSON(200, repo.Greet()) })
			return nil
		}
	})
}
```

```properties
spring.hertz.api.addr=127.0.0.1:8000
```

## Configuration

### `spring.hertz.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.hertz.<name>.addr` | — (required) | listen address `host:port`; the instance does not exist without it |
| `spring.hertz.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.hertz.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.hertz.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.hertz.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.hertz.<name>.tls.cert-file` / `key-file` | | server certificate and private key |
| `spring.hertz.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |
| `spring.hertz.<name>.register-func` | — | name of the `RegisterFunc` bean that registers this server's routes. Empty means the single `RegisterFunc` bean in the container — an error once several are registered |

The server bean is named `<name>`, after its entry.

## Registering routes

`RegisterFunc func(name string, s *Server) error` is the only code seam, and it is required: a
configured server without one fails at startup instead of silently serving nothing. It is called
once per entry with the entry's name and the live `*Server`, so routes, middleware and engine
tuning are all passed at registration time through `Server.Hertz()`:

```go
gs.Provide(func(repo *Repo) StarterHertz.RegisterFunc {
	return func(name string, s *StarterHertz.Server) error {
		s.Hertz().GET("/greet", func(_ context.Context, c *app.RequestContext) { c.JSON(200, repo.Greet()) })
		return nil
	}
})
```

The entry's `register-func` key selects the bean; an empty key means the single `RegisterFunc`
bean in the container. Two shapes:

- **One dispatcher.** One bean; every entry omits `register-func` and the function switches on
  `name`.
- **One bean per server.** N named beans; each entry names its own.

With several servers the second shape is recommended, so no single `switch` grows into an
invisible registry. The shapes cannot be mixed through the empty key: once more than one
`RegisterFunc` bean exists, an entry that omits `register-func` is an ambiguity error.

The starter builds the engine with hertz's `server.New`: it registers no route and installs no
middleware, not even recovery. Everything the engine serves is the application's.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | the simplest shape: one server, one `RegisterFunc` bean, two routes |
| [`examples/middleware`](examples/middleware/) | the application's own middleware chain — recovery, request ID, access log and CORS, all hand-written, since the starter ships none; shows engine-level vs group-level `Use`, why the access log must sit outside recovery, and what the engine's own `PanicHandler` already covers |
| [`examples/tls`](examples/tls/) | mutual TLS from configuration alone: the entry's `tls` block, with `ca-file` requiring client certificates; certificates are generated at startup, and a client without one is rejected |
| [`examples/multi-server-dispatch`](examples/multi-server-dispatch/) | the centralized shape: two servers and a single `RegisterFunc` dispatching on the entry name — `api` mounts routes and middleware, `admin` only a health route; no `register-func` keys |
| [`examples/multi-server-named-register`](examples/multi-server-named-register/) | the per-server shape: two servers, each selecting its own named `RegisterFunc` via `register-func`; shows why explicit selection keeps one instance from picking up another's routes |
| [`examples/validation`](examples/validation/) | binding and validation are the framework's: `BindAndValidate` with `vd` tags, with a 400 JSON body naming the failed field; the starter validates nothing |
| [`examples/observability`](examples/observability/) | OpenTelemetry configured once in `spring.observability`: trace propagation, spans on stdout and Prometheus `/metrics` on the actuator port; hertz is not a net/http server, so the application's line is a hand-written middleware against the OTel globals, emitting the same span and `http.server.request.duration` series `otelhttp` would |
| [`examples/stream`](examples/stream/) | server-sent events through `SetBodyStream`: events forwarded as they are produced, then the response ends; shows why a streaming instance raises `write-timeout`, which bounds the whole response |
| [`examples/idl`](examples/idl/) | an API defined in `idl/greet.idl` and served through `gs-http-gen`: generated binding, validation and OpenAPI document, mounted through a bridge between hertz's request world and the handlers' net/http one — SSE included; `check.sh` proves the committed generated code is current |

## Lifecycle

A misconfigured TLS block or a failing `RegisterFunc` fails at construction — never on the first
request. `Run` starts the engine after the readiness signal, and the engine binds its port there,
not at construction. `Stop` drains in-flight requests through the engine's `Shutdown`, and `Run`
then returns nil.

## Limits worth knowing

- **No policy is built in.** Recovery, tracing, request IDs, CORS, compression, security headers,
  health routes and governance belong to the application's `RegisterFunc`, which means them.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **A port conflict is found late, and as a panic.** The address is not probed at construction;
  an address the engine cannot listen on is reported by a panic out of `Run`, which Go-Spring's
  runtime recovers before shutting the application down. The effect is a failed startup, but
  `Run` never returns that error itself.
- **`ca-file` means mTLS.** Setting it requires and verifies client certificates; leave it empty
  for plain TLS.
- **The engine is mutable only through `RegisterFunc`.** The starter owns the listener, timeouts
  and TLS (`Config`); there is no second hook for them.
