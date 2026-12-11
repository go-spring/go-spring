# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` turns each `${spring.thrift.<name>}` entry into one Thrift server bean exported as a
`gs.Server`. The starter registers no service and installs no interceptor or middleware: a
`Driver` owns the whole assembly. The bundled `DefaultDriver` is the standard assembly (the configured address and wire settings, with no processor bound);
the application provides its own `Driver` bean when it wants to register services or add
native options.

```go
import StarterThrift "starter-thrift"

type apiDriver struct {
	StarterThrift.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterThrift.Config) (*StarterThrift.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.SetProcessor(proto.NewEchoServiceProcessor(&EchoService{}))
	return svr, nil
}

func init() {
	gs.Provide(func() StarterThrift.Driver { return apiDriver{} }).Name("thriftApiDriver")
}
```

```properties
spring.thrift.api.addr=:9292
spring.thrift.api.driver=thriftApiDriver
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.thrift.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.thrift.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.thrift.<name>.addr` | — (required) | Listen address; the instance does not exist without it |
| `spring.thrift.<name>.client-timeout` | `0` | Per-connection client socket timeout (`0` = none) |
| `spring.thrift.<name>.protocol` | `binary` | Wire protocol: `binary` / `compact` / `json` / `header` |
| `spring.thrift.<name>.transport` | `none` | Transport wrapper: `none` (raw socket) / `buffered` / `framed` |
| `spring.thrift.<name>.buffer-size` | `4096` | Buffer size for `buffered`, max frame size for `framed` |
| `spring.thrift.<name>.tls.enabled` | `false` | Serve TLS |
| `spring.thrift.<name>.tls.cert-file` | | Server certificate |
| `spring.thrift.<name>.tls.key-file` | | Server private key |
| `spring.thrift.<name>.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

Protocol and transport must match the client; a mismatch corrupts the wire.

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then bind the processor through `Server.SetProcessor`.
- **Replace**: return `StarterThrift.NewServer(cfg, processor)` with the processor you built (optionally decorated).

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then bind the processor through `Server.SetProcessor`.
- **Replace**: return `StarterThrift.NewServer(cfg, processor)` with the processor you built (optionally decorated).

## Lifecycle

An unknown protocol or transport fails at construction. `Run` binds the listener before the readiness signal (a port conflict or a bad TLS block fails there) and serves after it; `Stop` interrupts the accept loop and waits for in-flight connections with `TSimpleServer.Stop`. A Driver that binds no processor fails at Run.

## What lives in the application

Processor middleware (logging, recovery, tracing, metrics), the processor itself and governance are not built in. Add them in your Driver.
