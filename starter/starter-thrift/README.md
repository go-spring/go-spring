# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` adapts a Thrift `TSimpleServer` to the Go-Spring server lifecycle. It is a
component, not a leaf starter: it declares no `init()`, registers no bean and wraps the
processor with no middleware. The application builds the server with `StarterThrift.NewServer`,
passing its `thrift.TProcessor` (generated, or generated plus the application's own decorator),
and exports the resulting `gs.Server` itself.

```go
import StarterThrift "go-spring.org/starter-thrift"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.thrift.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.thrift.server.addr"))
}

// NewServer builds the server from ${spring.thrift.server} and binds the processor.
func NewServer(cfg StarterThrift.Config) (*StarterThrift.Server, error) {
	return StarterThrift.NewServer(cfg, proto.NewEchoServiceProcessor(&EchoService{}))
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.thrift.server.addr` | — (required) | Listen address; the server only starts when it is set |
| `spring.thrift.server.client-timeout` | `0` | Per-connection client socket timeout (`0` = none) |
| `spring.thrift.server.protocol` | `binary` | Wire protocol: `binary` / `compact` / `json` / `header` |
| `spring.thrift.server.transport` | `none` | Transport wrapper: `none` (raw socket) / `buffered` / `framed` |
| `spring.thrift.server.buffer-size` | `4096` | Buffer size for `buffered`, max frame size for `framed` |
| `spring.thrift.server.tls.enabled` | `false` | Serve TLS |
| `spring.thrift.server.tls.cert-file` | | Server certificate |
| `spring.thrift.server.tls.key-file` | | Server private key |
| `spring.thrift.server.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

Protocol and transport must match the client; a mismatch corrupts the wire.

## Lifecycle

`NewServer` validates the protocol and transport names at construction. `Run` assembles the
`TSimpleServer` and calls `Serve` after the readiness signal (the listener is bound there, so a
port conflict fails startup); `Stop` interrupts the accept loop and waits for in-flight
connections to finish.

## What lives in the application

Recovery, tracing, metrics, access logs and governance (rate limiting, fault injection) are not
built in. Wrap the `thrift.TProcessor` you pass in (`thrift.WrapProcessor` and
`thrift.ProcessorMiddleware`), or add them to the generated handler.
