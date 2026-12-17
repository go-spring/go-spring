# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` turns each `${spring.thrift.<name>}` entry into one Thrift server bean exported as
a `gs.Server`. The starter owns the server lifecycle (listener, wire settings, TLS) and builds the
standard assembly; the application supplies a `Driver` bean that builds each server and binds
its processor.

```go
import StarterThrift "go-spring.org/starter-thrift"

type apiDriver struct{ svc *EchoService }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterThrift.Config) (*StarterThrift.Server, error) {
	s, err := StarterThrift.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.SetProcessor(proto.NewEchoServiceProcessor(d.svc))
	return s, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterThrift.Driver { return &apiDriver{svc} }).Name("api")
}
```

```properties
spring.thrift.api.addr=:9292
spring.thrift.api.driver=api
```

## Configuration

Family level, under `spring.thrift`:

| Key | Default | Description |
| --- | --- | --- |
| `default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses. Set it once in a baseline instead of on every entry |

Per instance, under `spring.thrift.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `driver` | `spring.thrift.default-driver` | Name of the `Driver` bean that assembles this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
| `addr` | — (required) | Listen address; the instance does not exist without it |
| `client-timeout` | `0` | Per-connection client socket timeout (`0` = none) |
| `protocol` | `binary` | Wire protocol: `binary` / `compact` / `json` / `header` |
| `transport` | `none` | Transport wrapper: `none` (raw socket) / `buffered` / `framed` |
| `buffer-size` | `4096` | Buffer size for `buffered`, max frame size for `framed` |
| `tls.enabled` | `false` | Serve TLS |
| `tls.cert-file` | | Server certificate |
| `tls.key-file` | | Server private key |
| `tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

Protocol and transport must match the client; a mismatch corrupts the wire.

## Building the server

`Driver` is the only code seam:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server ready
to serve. The starter registers the bundled `DefaultDriver` — the validated wire settings,
no processor bound — unconditionally. An application contributes its own `Driver` bean and
the entry's `driver` key selects it; because the driver is a bean, it injects whatever the
processor needs.

The native `TSimpleServer` is built in `Run` from `Config`, so there is nothing to replace
beyond the processor: a driver binds its own through `Server.SetProcessor`, optionally
decorating one through `Server.Processor`. A server left on `DefaultDriver` has no processor
and fails at `Run` — visible, not silent. Never branch on `name` inside a driver —
`scripts/check-driver-name.sh` rejects it; a server serving a different processor is another
`Driver` bean.

## Lifecycle

An unknown protocol or transport fails at construction. `Run` binds the listener before the
readiness signal (a port conflict or a bad TLS block fails there) and serves after it; `Stop`
interrupts the accept loop and waits for in-flight connections with `TSimpleServer.Stop`.

## What lives in the application

Processor middleware (logging, recovery, tracing, metrics), the processor itself and governance
are not built in. Add them in your `Driver`.
