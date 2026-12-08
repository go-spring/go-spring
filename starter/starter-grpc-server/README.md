# starter-grpc-server

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` adapts a gRPC server to the Go-Spring server lifecycle. It is a
component, not a leaf starter: it declares no `init()`, registers no bean and ships no
interceptor. The application builds the server with `StarterGRPCServer.NewServer`, passing the
`ServiceRegister` that mounts its services (plus any `grpc.ServerOption` it wants), and
exports the resulting `gs.Server` itself.

```go
import StarterGRPCServer "go-spring.org/starter-grpc-server"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.grpc.server.addr"))
}

// NewServer builds the server from ${spring.grpc.server} and registers services.
func NewServer(cfg StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	return StarterGRPCServer.NewServer(cfg, registerServices)
}

// registerServices owns the server: health service, application interceptors, services.
func registerServices(svr *grpc.Server) {
	proto.RegisterEchoServiceServer(svr, &EchoService{})
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.grpc.server.addr` | — (required) | Listen address; the server only starts when it is set |
| `spring.grpc.server.connection-timeout` | `0` | Connection timeout (`0` keeps the gRPC default) |
| `spring.grpc.server.max-recv-msg-size` | `0` | Maximum inbound message size in bytes (`0` keeps the gRPC default) |
| `spring.grpc.server.max-send-msg-size` | `0` | Maximum outbound message size in bytes (`0` keeps the gRPC default) |
| `spring.grpc.server.max-concurrent-streams` | `0` | Maximum concurrent streams per connection (`0` keeps the gRPC default) |
| `spring.grpc.server.keepalive.time` | `0` | Keepalive ping interval |
| `spring.grpc.server.keepalive.timeout` | `0` | Keepalive ping timeout |
| `spring.grpc.server.keepalive.max-connection-idle` | `0` | Idle connection age before close |
| `spring.grpc.server.keepalive.max-connection-age` | `0` | Maximum connection age before close |
| `spring.grpc.server.tls.enabled` | `false` | Serve TLS |
| `spring.grpc.server.tls.cert-file` | | Server certificate |
| `spring.grpc.server.tls.key-file` | | Server private key |
| `spring.grpc.server.tls.ca-file` | | Trusted client CAs; when set, client certificates are required (mTLS) |

## Lifecycle

`NewServer` builds the `grpc.Server` and runs the register at construction, so a bad TLS block
fails there. `Run` binds the listener immediately (a port conflict fails startup) and serves after
the readiness signal; `Stop` drains in-flight RPCs with `grpc.Server.GracefulStop`.

## What lives in the application

Recovery, tracing, metrics, access logs, the `grpc_health_v1` service, validation, governance
(rate limiting, fault injection) and load-test identification are not built in. Add them in the
`ServiceRegister` or through the `grpc.ServerOption` values passed to `NewServer`.
