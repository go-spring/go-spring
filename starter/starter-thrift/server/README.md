# starter-thrift/server

[English](README.md) | [中文](README_CN.md)

Runs Thrift inside a Go-Spring application: one server per configured entry. The starter
decides which servers exist, where they listen and how they speak the wire; the application's
`Server` bean builds each server and binds its processor. Design notes live in the package
docs (`go doc go-spring.org/starter-thrift/server`).

## Quick start

```go
type apiServer struct{ svc *EchoService }

func (s *apiServer) Build(ctx context.Context, name string, config StarterThriftServer.Config, runtime *inbound.Runtime) (*StarterThriftServer.Instance, error) {
	instance, err := StarterThriftServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.Processor = proto.NewEchoServiceProcessor(s.svc)
	return instance, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterThriftServer.Server { return &apiServer{svc} }).Name("api")
}
```

```properties
spring.thrift.api.addr=:9292
```

## Configuration

### `spring.thrift.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.thrift.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.thrift.<name>.client-timeout` | `0` | per-connection client socket timeout (`0` = none) |
| `spring.thrift.<name>.protocol` | `binary` | wire protocol: `binary` / `compact` / `json` / `header` |
| `spring.thrift.<name>.transport` | `none` | transport wrapper: `none` (raw socket) / `buffered` / `framed`; `protocol=header` cannot be paired with `framed` and is rejected at bind time |
| `spring.thrift.<name>.buffer-size` | `4096` | buffer size for `buffered`, max frame size for `framed` |
| `spring.thrift.<name>.tls.enabled` | `false` | serve TLS |
| `spring.thrift.<name>.tls.cert-file` | | server certificate |
| `spring.thrift.<name>.tls.key-file` | | server private key |
| `spring.thrift.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

Protocol and transport must match the client; a mismatch corrupts the wire.

## Building the server

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.thrift.<name>` requires exactly one `Server` bean, named
`<name>`; an entry without one fails construction. There is no selection key. The bundled
`NewInstance` — the standard assembly of `Config` with its protocol and transport names
validated — is not registered as a bean; an application's `Server` bean calls it inside
`Build` and binds its processor on what comes back. Because `Server` is a bean type, it
injects whatever the processor needs.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then set `Instance.Processor` to your
  processor, or to a decorator around the generated one. This is the quick-start shape.
- **REPLACE.** Build the `Instance` your own way — `&Instance{Config: config, Processor: proc}` —
  and return it from your `Server` bean. You own the `Config` the TSimpleServer is built
  from; the lifecycle stays with the starter (`Run` listens before the ready signal, `Stop`
  interrupts).

Per-server differences live in `Config`; a server with a different processor is a different
`Server` bean. Never branch on `name` inside a `Server` bean —
`scripts/check-driver-name.sh` rejects it.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic/`](examples/basic/) | the simplest shape: one server, one `Server` bean, the generated `EchoService` processor wrapped in a logging decorator; compact protocol over framed transport, matched by the client |

## Lifecycle

An unknown protocol or transport, an error from the `Server`, an instance with no
processor, or a bad TLS block fails at construction. `Run` listens before the readiness
signal — a port conflict fails there — and serves once the signal comes, until `Stop`
interrupts the accept loop and waits for in-flight connections.

## Limits worth knowing

- **No policy is built in.** Processor middleware, tracing, metrics, access logs and
  governance belong to the application's `Server`, which means them.
- **The wire settings are a contract with the client.** Protocol and transport must match;
  a mismatch corrupts the wire.
- **The TLS block is read at construction.** `cert-file` and
  `key-file` are the server pair; `ca-file` means mTLS, requiring and verifying client
  certificates.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
