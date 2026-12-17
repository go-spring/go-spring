# starter-kratos

[English](README.md) | [中文](README_CN.md)

Runs kratos' transport servers inside a Go-Spring application. Each
sub-package is its own starter with its own key family. Kratos has no runtime
config-file format: its native configuration is transport options plus
`kratos.Option`s, so the starter binds only the endpoint and identity and
leaves the rest to native code seams.

| Sub-package | Key family | Native server | Accessor on `*Server` | Native app options |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `s.GRPC()` | `[]kratos.Option` to `NewServer` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `s.HTTP()` | `[]kratos.Option` to `NewServer` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `s.WS()` | `[]kratos.Option` to `NewServer` |

The split is the point:

- **Kratos' multi-server model is kept.** Every
  `${spring.kratos-<proto>.<name>}` entry is its own native server, with its own
  listener, port and `kratos.App`. Kratos runs several transports per process,
  so the starter does too; entries are not flattened into one server.
- **The starter binds the endpoint and identity only.** `addr` is the one
  required key; `name`, `network` and (for gRPC/HTTP) `timeout` are the only
  others. Everything kratos expresses as code — registries, TLS, interceptors,
  middleware, tracing, metrics — stays native code.
- **One code seam assembles the application.** Every sub-package registers a
  `DefaultDriver` — `NewServer` on `Config`, nothing mounted — and the
  application's `Driver` bean builds on it and registers routes or services on
  the native transport; the entry's `driver` key names it.
- **Native `kratos.Option`s are work inside the driver.** Registries
  (`kratos.Registrar`), metadata and start/stop hooks — the pieces that must
  exist when the `kratos.App` is built — are passed to `NewServer(name, c,
  opts...)` by the driver.

## Quick start

```go
import (
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	s, err := StarterKratosHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Route("/").GET("/hello", hello)
	return s, nil
}

func init() {
	gs.Provide(func() StarterKratosHTTP.Driver { return apiDriver{} }).Name("api")
}
```

```properties
spring.kratos-http.api.addr=127.0.0.1:8000
spring.kratos-http.api.driver=api
```

A native `kratos.Option`, such as an etcd registrar, is handed to `NewServer`
by the driver:

```go
func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosGRPC.Config) (*StarterKratosGRPC.Server, error) {
	s, err := StarterKratosGRPC.NewServer(name, c, kratos.Registrar(d.reg))
	if err != nil {
		return nil, err
	}
	pb.RegisterGreeterServer(s.GRPC(), &Greeter{repo: d.repo})
	return s, nil
}
```

## Configuration

Only `addr` is required. There is no `enabled` key: a process with no entries
registers no servers. Each family also accepts `spring.kratos-<proto>.default-driver`,
the `Driver` bean every entry with no `driver` key of its own uses.

### `spring.kratos-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `driver` | `spring.kratos-<proto>.default-driver` | Name of the `Driver` bean; empty means the single one in the container — an ambiguity error once the application contributes its own |
| `addr` | — (required) | gRPC listen address |
| `name` | `kratos-grpc` | kratos app name |
| `network` | | Listen network; empty means kratos' default (`tcp`) |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `driver` | `spring.kratos-<proto>.default-driver` | Name of the `Driver` bean; empty means the single one in the container — an ambiguity error once the application contributes its own |
| `addr` | — (required) | HTTP listen address |
| `name` | `kratos-http` | kratos app name |
| `network` | | Listen network; empty means kratos' default (`tcp`) |
| `timeout` | `1s` | Transport per-request timeout |

### `spring.kratos-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `driver` | `spring.kratos-<proto>.default-driver` | Name of the `Driver` bean; empty means the single one in the container — an ambiguity error once the application contributes its own |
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
| [`grpc/examples/basic`](grpc/examples/basic/) | one server, an injected `Driver`, and gRPC status codes for business failures |
| [`grpc/examples/middleware`](grpc/examples/middleware/) | two named `Driver` beans selected by `driver`, native kratos middleware via `s.GRPC().Use`, and a `kratos.Registrar` handed to `NewServer` |
| [`grpc/examples/stream`](grpc/examples/stream/) | server-, client- and bidirectional streaming on a hand-written `grpc.ServiceDesc` |
| [`grpc/examples/observability`](grpc/examples/observability/) | native kratos tracing and metrics middleware read back offline from an in-memory exporter and a manual metric reader |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | etcd registration as a native `kratos.Registrar` handed to `NewServer` by the Driver; the self-test discovers the server by name (needs etcd) |
| [`http/examples/basic`](http/examples/basic/) | one server, an injected `Driver`, and a native kratos 400 |
| [`http/examples/middleware`](http/examples/middleware/) | two named `Driver` beans, native kratos middleware via `s.HTTP().Use` + `ctx.Middleware`, and a registrar handed to `NewServer` |
| [`http/examples/validation`](http/examples/validation/) | JSON validation before business code; invalid requests never increment the business counter |
| [`http/examples/observability`](http/examples/observability/) | native kratos tracing and metrics middleware read back offline |
| [`ws/examples/basic`](ws/examples/basic/) | one WebSocket server, a `Driver`, and a framed message handler |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP and gRPC in one process: one shared `Greeter` bean behind both protocols, verified with real HTTP and gRPC clients |

Two topics from the wider starter matrix are intentionally absent. **TLS** is a
native transport option (`kgrpc.TLSConfig`/`khttp.TLSConfig`): `Config` does not
carry it, and no example shows a driver building the transport itself for it.
**Retry** has no native kratos middleware in v2.9.2, so a hand-rolled retry loop
would teach no framework seam. Both are extensions, not Go-Spring keys.

## Building the server

Each sub-package exports the same seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

It is called once per entry with that entry's name and `Config`, and returns the
server ready to serve. The starter registers the bundled `DefaultDriver` —
`NewServer` on `Config`, nothing mounted — unconditionally, and the application
contributes its own `Driver` bean; the entry's `driver` key selects it, or the
family-level `default-driver` does once for every entry. Because the driver is a
bean, it injects whatever the routes or services need. A server with different
routes is another Driver bean (`grpc/examples/middleware`), never a branch on
the name a driver is handed — `scripts/check-driver-name.sh` rejects it.

Middleware is not an app option in kratos. Install it on the native transport
inside the driver: `s.GRPC().Use("/*", mw...)`, `s.HTTP().Use("/*", mw...)`
(then run it through `ctx.Middleware`), or bind handlers on `s.WS()`. Native
`kratos.Option`s for the App are passed to `NewServer(name, c, opts...)`.

The beans are named `kratos-grpc.<name>`, `kratos-http.<name>` and
`kratos-ws.<name>`: an http, grpc or ws entry may share the same instance name,
so a bare name would collide across families.

## Lifecycle

`NewServer` builds the native transport and the `kratos.App`; the Driver hands
it the options and mounts on the result. An error from the Driver fails
construction. `Run` starts
`app.Run()` after the readiness signal; kratos binds the listener there, so a
port conflict surfaces at `Run`. `Stop` signals `Run`, which tears the App down
with `app.Stop()`.

## Limits worth knowing

- **The transport is bare.** Recovery, tracing, metrics, access logs, request
  IDs, the kratos log bridge and governance are not installed; the application
  adds them, which means owning their policy.
- **No TLS key.** Kratos expresses TLS as a native transport option, while
  `Config` is endpoint and identity only and `NewServer` takes app-level
  `kratos.Option`s. A driver that needs TLS builds the transport with the
  native package itself and hands it to its own `kratos.App`; no example does
  yet. Not a Go-Spring key.
- **WebSocket entries need distinct paths.** kratos-transport registers its
  upgrade handler on the process-global default `http.ServeMux`, so two
  WebSocket entries in one process must use different `path` values; the same
  path panics at construction even when the addresses differ.
- **A port conflict is found at Run, not at construction.** The address is not
  probed before the `kratos.App` starts.
- **One `kratos.App` per entry.** Each entry's Driver hands `NewServer` its own
  options, so an option that must differ per entry is another Driver bean.
