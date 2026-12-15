# starter-kratos

[English](README.md) | [中文](README_CN.md)

Runs kratos' transport servers inside a Go-Spring application. Each
sub-package is its own starter with its own key family. Kratos has no runtime
config-file format: its native configuration is transport options plus
`kratos.Option`s, so the starter binds only the endpoint and identity and
leaves the rest to native code seams.

| Sub-package | Key family | Native server | `RegisterFunc` accessor | `OptionsFunc` |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `s.GRPC()` | `[]kratos.Option` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `s.HTTP()` | `[]kratos.Option` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `s.WS()` | `[]kratos.Option` |

The split is the point:

- **Kratos' multi-server model is kept.** Every
  `${spring.kratos-<proto>.<name>}` entry is its own native server, with its own
  listener, port and `kratos.App`. Kratos runs several transports per process,
  so the starter does too; entries are not flattened into one server.
- **The starter binds the endpoint and identity only.** `addr` is the one
  required key; `name`, `network` and (for gRPC/HTTP) `timeout` are the only
  others. Everything kratos expresses as code — registries, TLS, interceptors,
  middleware, tracing, metrics — stays native code.
- **Registration is required.** A `RegisterFunc` bean registers routes or
  services on the native transport. A configured entry without one fails at
  dependency resolution instead of silently serving nothing.
- **Native `kratos.Option`s have one hook.** `OptionsFunc` contributes
  registries (`kratos.Registrar`), metadata and start/stop hooks — the pieces
  that must exist when the `kratos.App` is built.

## Quick start

```go
import (
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

func init() {
	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(name string, s *StarterKratosHTTP.Server) error {
			s.HTTP().Route("/").GET("/hello", hello)
			return nil
		}
	})
}
```

```properties
spring.kratos-http.api.addr=127.0.0.1:8000
```

A native `kratos.Option`, such as an etcd registrar:

```go
gs.Provide(func() StarterKratosGRPC.OptionsFunc {
	return func(c StarterKratosGRPC.Config) ([]kratos.Option, error) {
		return []kratos.Option{kratos.Registrar(reg)}, nil
	}
})
```

## Configuration

Only `addr` is required. There is no `enabled` key: a process with no entries
registers no servers, and a configured entry requires a `RegisterFunc`.

### `spring.kratos-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean; empty means the single one in the container |
| `addr` | — (required) | gRPC listen address |
| `name` | `kratos-grpc` | kratos app name |
| `network` | | Listen network; empty means kratos' default (`tcp`) |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean; empty means the single one in the container |
| `addr` | — (required) | HTTP listen address |
| `name` | `kratos-http` | kratos app name |
| `network` | | Listen network; empty means kratos' default (`tcp`) |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean; empty means the single one in the container |
| `addr` | — (required) | WebSocket listen address |
| `name` | `kratos-ws` | kratos app name |
| `network` | | Listen network; empty means the transport's default |
| `path` | `/` | WebSocket upgrade path |

WebSocket frames are binary and symmetric:
`<4-byte little-endian uint32 messageType><JSON payload>`.

## Examples

Every example is its own module and self-asserts with a real client. All but
`naming-etcd` need no external service.

| Directory | What it shows |
| --- | --- |
| [`grpc/examples/basic`](grpc/examples/basic/) | one server, a required `RegisterFunc`, an injected handler bean, and gRPC status codes for business failures |
| [`grpc/examples/middleware`](grpc/examples/middleware/) | two named `RegisterFunc` beans selected by `register-func`, native kratos middleware via `s.GRPC().Use`, and a `kratos.Registrar` from `OptionsFunc` |
| [`grpc/examples/stream`](grpc/examples/stream/) | server-, client- and bidirectional streaming on a hand-written `grpc.ServiceDesc` |
| [`grpc/examples/observability`](grpc/examples/observability/) | native kratos tracing and metrics middleware read back offline from an in-memory exporter and a manual metric reader |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | etcd registration as a native `kratos.Registrar` from `OptionsFunc`; the self-test discovers the server by name (needs etcd) |
| [`http/examples/basic`](http/examples/basic/) | one server, a required `RegisterFunc`, an injected handler bean, and a native kratos 400 |
| [`http/examples/middleware`](http/examples/middleware/) | two named `RegisterFunc` beans, native kratos middleware via `s.HTTP().Use` + `ctx.Middleware`, and a registrar from `OptionsFunc` |
| [`http/examples/validation`](http/examples/validation/) | JSON validation before business code; invalid requests never increment the business counter |
| [`http/examples/observability`](http/examples/observability/) | native kratos tracing and metrics middleware read back offline |
| [`ws/examples/basic`](ws/examples/basic/) | one WebSocket server, a required `RegisterFunc`, and a framed message handler |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP and gRPC in one process: one shared `Greeter` bean behind both protocols, verified with real HTTP and gRPC clients |

Two topics from the wider starter matrix are intentionally absent. **TLS** needs
a native transport-option seam (`kgrpc.TLSConfig`/`khttp.TLSConfig`), which the
current contract does not expose: `OptionsFunc` is app-level `kratos.Option`
only. **Retry** has no native kratos middleware in v2.9.2, so a hand-rolled
retry loop would teach no framework seam. Both are extensions, not Go-Spring
keys.

## Registration seam

`RegisterFunc` is required and receives the live `*Server` once per entry. It
registers on the native transport through the accessor:

```go
gs.Provide(func(repo *Repo) StarterKratosGRPC.RegisterFunc {
	return func(name string, s *StarterKratosGRPC.Server) error {
		pb.RegisterGreeterServer(s.GRPC(), &Greeter{repo: repo})
		return nil
	}
})
```

The entry's `register-func` key selects the bean by explicit config; empty means
the single `RegisterFunc` bean in the container. One bean can serve every entry
when its function dispatches on `name`. The beans are named
`kratos-grpc.<name>`, `kratos-http.<name>` and `kratos-ws.<name>`: an http, grpc
or ws entry may share the same instance name, so a bare name would collide
across families.

Middleware is not an app option in kratos. Install it on the native transport
inside `RegisterFunc`: `s.GRPC().Use("/*", mw...)`, `s.HTTP().Use("/*", mw...)`
(then run it through `ctx.Middleware`), or bind handlers on `s.WS()`.

## Lifecycle

`newServer` builds the native transport, the `kratos.App` and the
`OptionsFunc` options, then hands the live server to `RegisterFunc`. An
`OptionsFunc` error or a registration error fails construction. `Run` starts
`app.Run()` after the readiness signal; kratos binds the listener there, so a
port conflict surfaces at `Run`. `Stop` signals `Run`, which tears the App down
with `app.Stop()`.

## Limits worth knowing

- **The transport is bare.** Recovery, tracing, metrics, access logs, request
  IDs, the kratos log bridge and governance are not installed; the application
  adds them, which means owning their policy.
- **No TLS key.** Kratos expresses TLS as a native transport option, while
  `OptionsFunc` is an app-level `kratos.Option` seam and `Config` is endpoint
  and identity only. There is therefore no transport-option seam for TLS yet;
  adding one is the next extension, not a Go-Spring key.
- **WebSocket entries need distinct paths.** kratos-transport registers its
  upgrade handler on the process-global default `http.ServeMux`, so two
  WebSocket entries in one process must use different `path` values; the same
  path panics at construction even when the addresses differ.
- **A port conflict is found at Run, not at construction.** The address is not
  probed before the `kratos.App` starts.
- **One `kratos.App` per entry.** The options from a single `OptionsFunc` bean
  are shared by every entry of that sub-package; an option that must differ per
  entry is not expressible today.
