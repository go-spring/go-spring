# starter-kratos

[English](README.md) | [中文](README_CN.md)

Runs kratos' transport servers inside a Go-Spring application: one server per configured
entry. Each sub-package is its own starter with its own key family. The starter decides
which servers exist, where they listen and which kratos app name they carry; the
application's `Server` bean builds each server and registers its routes or services.
Kratos has no runtime config-file format: its native configuration is transport options
plus `kratos.Option`s, so the starter binds only the endpoint and identity and leaves the
rest to the `Server` bean. Design notes live in the package docs
(`go doc go-spring.org/starter-kratos/http`, `.../grpc`, `.../ws`).

| Sub-package | Key family | Native server | Field on `*Instance` | Native app options |
| --- | --- | --- | --- | --- |
| `grpc` | `spring.kratos-grpc.<name>` | `transport/grpc.Server` | `instance.GRPC` | `[]kratos.Option` to `NewInstance` |
| `http` | `spring.kratos-http.<name>` | `transport/http.Server` | `instance.HTTP` | `[]kratos.Option` to `NewInstance` |
| `ws` | `spring.kratos-ws.<name>` | kratos-transport `websocket.Server` | `instance.WS` | `[]kratos.Option` to `NewInstance` |

- **Kratos' multi-server model is kept.** Every `${spring.kratos-<proto>.<name>}` entry is
  its own native server, with its own listener, port and `kratos.App`. Kratos runs several
  transports per process, so the starter does too; entries are not flattened into one
  server.
- **The starter binds the endpoint, identity and the shared `tls` block.** `addr` is the one
  required key; `name`, `network`, `timeout` (gRPC and HTTP), `path` (WebSocket) and `tls.*`
  are the only others. Everything kratos expresses as code — registries, interceptors,
  middleware, tracing, metrics — stays native code inside the `Server` bean.
- **One code seam assembles the application.** Every sub-package exports the same
  `Server` interface. The application provides one `Server` bean per entry, named after
  the entry; the bean calls `NewInstance` for the standard assembly and registers routes or
  services on the native transport that comes back.

## Quick start

```go
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKratosHTTP.Config, runtime *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	instance, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.HTTP.Route("/").GET("/hello", hello)
	return instance, nil
}

func init() {
	gs.Provide(func() StarterKratosHTTP.Server { return apiServer{} }).Name("api")
}
```

```properties
spring.kratos-http.api.addr=127.0.0.1:8000
```

A native `kratos.Option`, such as an etcd registrar, is handed to `NewInstance` by the
`Server` bean:

```go
func (s *apiServer) Build(ctx context.Context, name string, config StarterKratosGRPC.Config, runtime *inbound.Runtime) (*StarterKratosGRPC.Instance, error) {
	instance, err := StarterKratosGRPC.NewInstance(config, kratos.Registrar(s.reg))
	if err != nil {
		return nil, err
	}
	pb.RegisterGreeterServer(instance.GRPC, &Greeter{repo: s.repo})
	return instance, nil
}
```

## Configuration

Only `addr` is required. There is no `enabled` key: a process with no entries registers no
servers.

### `spring.kratos-grpc.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.kratos-grpc.<name>.addr` | — (required) | gRPC listen address |
| `spring.kratos-grpc.<name>.name` | `kratos-grpc` | kratos app name |
| `spring.kratos-grpc.<name>.network` | | listen network; empty means kratos' default (`tcp`) |
| `spring.kratos-grpc.<name>.timeout` | `1s` | transport per-request timeout; `0` turns it off |
| `spring.kratos-grpc.<name>.tls.enabled` | `false` | serve gRPC over TLS |
| `spring.kratos-grpc.<name>.tls.cert-file` | | server certificate |
| `spring.kratos-grpc.<name>.tls.key-file` | | server private key |
| `spring.kratos-grpc.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

### `spring.kratos-http.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.kratos-http.<name>.addr` | — (required) | HTTP listen address |
| `spring.kratos-http.<name>.name` | `kratos-http` | kratos app name |
| `spring.kratos-http.<name>.network` | | listen network; empty means kratos' default (`tcp`) |
| `spring.kratos-http.<name>.timeout` | `1s` | transport per-request timeout; `0` turns it off |
| `spring.kratos-http.<name>.tls.enabled` | `false` | serve HTTP over TLS |
| `spring.kratos-http.<name>.tls.cert-file` | | server certificate |
| `spring.kratos-http.<name>.tls.key-file` | | server private key |
| `spring.kratos-http.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

### `spring.kratos-ws.<name>`

| Key | Default | Description |
| --- | --- | --- |
| `spring.kratos-ws.<name>.addr` | — (required) | WebSocket listen address |
| `spring.kratos-ws.<name>.name` | `kratos-ws` | kratos app name |
| `spring.kratos-ws.<name>.network` | | listen network; empty means the transport's default |
| `spring.kratos-ws.<name>.path` | `/` | WebSocket upgrade path |
| `spring.kratos-ws.<name>.tls.enabled` | `false` | serve WebSocket over TLS |
| `spring.kratos-ws.<name>.tls.cert-file` | | server certificate |
| `spring.kratos-ws.<name>.tls.key-file` | | server private key |
| `spring.kratos-ws.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The `tls` block is the shared one (`security.TLSConfig`). `NewInstance` builds the server
certificate pair from `cert-file`/`key-file` and hands it to the transport's own TLS option
(`kgrpc.TLSConfig`, `khttp.TLSConfig`, `kws.WithTLSConfig`); `ca-file` turns on mutual TLS.
The block's `tls.server-name` and `tls.insecure-skip-verify` are client-side knobs; a server
binds them and ignores them. Off by default, a server is exactly what it was without the
block.

The application's `Server` bean is named `<name>`, and the `gs.Server` each starter
exports is named `kratos-grpc.<name>`, `kratos-http.<name>` or `kratos-ws.<name>`: an
http, grpc or ws entry may share the same instance name, so a bare name would collide
across families.

WebSocket frames are binary and symmetric:
`<4-byte little-endian uint32 messageType><JSON payload>`.

## Examples

Every example is its own module and self-asserts with a real client. All but
`naming-etcd` need no external service.

| Directory | What it shows |
| --- | --- |
| [`grpc/examples/basic`](grpc/examples/basic/) | one server, one `Server` bean, and gRPC status codes for business failures |
| [`grpc/examples/middleware`](grpc/examples/middleware/) | two `Server` beans, native kratos middleware via `instance.GRPC.Use`, and a `kratos.Registrar` handed to `NewInstance` |
| [`grpc/examples/stream`](grpc/examples/stream/) | server-, client- and bidirectional streaming on a hand-written `grpc.ServiceDesc` |
| [`grpc/examples/observability`](grpc/examples/observability/) | native kratos tracing and metrics middleware read back offline from an in-memory exporter and a manual metric reader |
| [`grpc/examples/naming-etcd`](grpc/examples/naming-etcd/) | etcd registration as a native `kratos.Registrar` handed to `NewInstance` by the `Server` bean; the self-test discovers the server by name (needs etcd) |
| [`http/examples/basic`](http/examples/basic/) | one server, one `Server` bean, and a native kratos 400 |
| [`http/examples/middleware`](http/examples/middleware/) | two `Server` beans, native kratos middleware via `instance.HTTP.Use` + `ctx.Middleware`, and a registrar handed to `NewInstance` |
| [`http/examples/validation`](http/examples/validation/) | JSON validation before business code; invalid requests never increment the business counter |
| [`http/examples/observability`](http/examples/observability/) | native kratos tracing and metrics middleware read back offline |
| [`ws/examples/basic`](ws/examples/basic/) | one WebSocket server, one `Server` bean, and a framed message handler |
| [`examples/http-grpc`](examples/http-grpc/) | HTTP and gRPC in one process: one shared `Greeter` bean behind both protocols, verified with real HTTP and gRPC clients |

**TLS** is the `tls` block on each entry, handed to the transport's own TLS option by
`NewInstance`; no example shows it, because the test suite does (`TestServerStarterTLS` in
each sub-package). One topic from the wider starter matrix is absent. **Retry** has no
native kratos middleware in v2.9.2, so a hand-rolled retry loop would teach no framework
seam. It is an extension, not a Go-Spring key.

## Building the server

Each sub-package exports the same seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.kratos-<proto>.<name>` requires exactly one `Server` bean,
named `<name>`; an entry without one fails construction. There is no selection key. The
bundled `NewInstance` — the standard assembly of the native transport server and the
`kratos.App` carrying the service name — is not registered as a bean; an application's
`Server` bean calls it inside `Build` and registers on `Instance.GRPC`, `Instance.HTTP`
or `Instance.WS`. Because `Server` is a bean type, it injects whatever the routes or
services need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then register routes, services or handlers
  on the native transport server. This is the quick-start shape.
- **REPLACE.** Native `kratos.Option` values exist only when the `kratos.App` is built,
  so a `Server` bean that needs a registry, metadata or start/stop hooks calls
  `NewInstance(config, opts...)` with them, then registers on the result
  (`grpc/examples/naming-etcd`). A `Server` bean that wants a different transport server
  builds it with the native package and returns its own `Instance`.

Middleware is not an app option in kratos. Install it on the native transport:
`instance.GRPC.Use("/*", mw...)`, `instance.HTTP.Use("/*", mw...)` (then run it through
`ctx.Middleware`), or bind handlers on `instance.WS`.

Per-server differences live in `Config`; a server with different routes is a different
`Server` bean (`grpc/examples/middleware`), never a branch on `name` inside a `Server`
bean — `scripts/check-driver-name.sh` rejects it.

## Lifecycle

`NewInstance` builds the native transport and the `kratos.App`; the `Server` bean hands
it the options and registers on the result. An error from the `Server`, or a `tls` block that
cannot be built, fails construction.
`Run` starts `app.Run()` after the readiness signal; kratos binds the listener there, so a
port conflict surfaces at `Run`. `Stop` tears the App down with `app.Stop()` directly,
and `Run` returns as a result.

## Limits worth knowing

- **The transport is bare.** Recovery, tracing, metrics, access logs, request IDs, the
  kratos log bridge and governance are not installed; the application adds them, which
  means owning their policy.
- **TLS is the `tls` block and nothing more.** Kratos' other native transport options are
  not Go-Spring keys: a `Server` bean that needs one builds the transport with
  `kgrpc.NewServer`/`khttp.NewServer`/`kws.NewServer` itself, and adds its own
  `TLSConfig` option instead of the block.
- **WebSocket entries need distinct paths.** kratos-transport registers its upgrade
  handler on the process-global default `http.ServeMux`, so two WebSocket entries in one
  process must use different `path` values; the same path panics at construction even when
  the addresses differ.
- **A port conflict is found at Run, not at construction.** The address is not probed
  before the `kratos.App` starts.
- **One `kratos.App` per entry.** Each entry's `Server` bean hands `NewInstance` its own
  options, so an option that must differ per entry is another `Server` bean.
