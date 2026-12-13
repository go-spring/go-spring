# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` turns each `${spring.thrift.<name>}` entry into one Thrift server bean exported as
a `gs.Server`. The starter owns the server lifecycle (listener, wire settings, TLS) and builds the
standard assembly; the application supplies a `RegisterFunc` bean that binds its processor.

```go
import StarterThrift "go-spring.org/starter-thrift"

func init() {
	gs.Provide(func() StarterThrift.RegisterFunc {
		return func(name string, s *StarterThrift.Server) error {
			s.SetProcessor(proto.NewEchoServiceProcessor(&EchoService{}))
			return nil
		}
	})
}
```

```properties
spring.thrift.api.addr=:9292
```

A single `RegisterFunc` bean serves every instance; dispatch on the `name` it is handed when
they differ. Without a `RegisterFunc` bean the starter creates no server.

## Configuration

Per instance, under `spring.thrift.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `register-func` | — | Name of the `RegisterFunc` bean that binds this instance's processor. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one; once several exist, an empty key is an ambiguity error, so name the bean to use |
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

## Registering the processor

`RegisterFunc` receives the live `*Server` and binds the processor it will serve through
`Server.SetProcessor`. The address, protocol, transport and TLS stay in `Config`, owned by the
starter. A `RegisterFunc` that binds no processor fails at `Run`; interceptors and policy around
the processor are the application's concern, and `Server.Processor()` exposes an already-bound
processor for wrapping.

## Lifecycle

An unknown protocol or transport fails at construction. `Run` binds the listener before the
readiness signal (a port conflict or a bad TLS block fails there) and serves after it; `Stop`
interrupts the accept loop and waits for in-flight connections with `TSimpleServer.Stop`.

## What lives in the application

Processor middleware (logging, recovery, tracing, metrics), the processor itself and governance
are not built in. Add them in your `RegisterFunc`.
