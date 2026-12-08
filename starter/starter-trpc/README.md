# starter-trpc

[English](README.md) | [中文](README_CN.md)

`starter-trpc` adapts a tRPC server to the Go-Spring server lifecycle. It is a component, not a
leaf starter: it declares no `init()`, registers no bean, installs no log bridge and ships no
filter. The application builds the server with `StarterTRPC.NewServer`, passing the
`ServiceRegister` that mounts its services, and exports the resulting `gs.Server` itself. The
server is built from a programmatic `trpc.Config`; there is no `trpc_go.yaml`.

```go
import StarterTRPC "go-spring.org/starter-trpc"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.trpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.trpc.server.addr"))
}

// NewServer builds the server from ${spring.trpc.server} and registers services.
func NewServer(cfg StarterTRPC.Config) (*StarterTRPC.Server, error) {
	return StarterTRPC.NewServer(cfg, registerServices)
}

// registerServices owns the server: filters, then services.
func registerServices(s *server.Server) {
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{})
}
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.trpc.server.addr` | — (required) | Listen address, split into tRPC's IP/Port; the server only starts when it is set |
| `spring.trpc.server.name` | `trpc.helloworld.greet.GreetService` | Fully-qualified tRPC service name; must match the generated client stub's callee |
| `spring.trpc.server.network` | `tcp` | Listen network |
| `spring.trpc.server.protocol` | `trpc` | Wire protocol |

## Lifecycle

`NewServer` validates the address, builds the `trpc.Config`, creates the server with
`trpc.NewServerWithConfig` and runs the register at construction. `Run` calls `Serve` in a
goroutine after the readiness signal and parks until the server exits; `Stop` closes the server
with `server.Close(nil)`, which unblocks `Serve`, and makes `Run` return.

## What lives in the application

Recovery, tracing, metrics, governance (rate limiting, fault injection), load-test
identification and tRPC's log routing are not built in. Register filters on the `server.Server`
in the `ServiceRegister`, or add them to the service's filter chain.
