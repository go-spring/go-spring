# starter-grpc

[English](README.md) | [中文](README_CN.md)

`starter-grpc-server` provides a [google.golang.org/grpc](https://pkg.go.dev/google.golang.org/grpc)
server wrapper for Go-Spring applications: register your service, and the starter
handles listener setup, lifecycle, and graceful shutdown.

## Installation

```bash
go get go-spring.org/starter-grpc
```

## Quick Start

### 1. Import the `starter-grpc-server` package

```go
import "go-spring.org/starter-grpc-server"
```

### 2. Configure the gRPC server

Add gRPC configuration in your project's [configuration file](example/conf/app.properties):

```properties
spring.http.server.enabled=false
spring.grpc.server.addr=:9494

# Message-size caps and concurrency limits (0 keeps the gRPC default).
spring.grpc.server.max-recv-msg-size=4194304
spring.grpc.server.max-send-msg-size=4194304
spring.grpc.server.max-concurrent-streams=100
spring.grpc.server.connection-timeout=0

# Server-side keepalive enforcement (0 leaves gRPC defaults intact).
spring.grpc.server.keepalive.time=2h
spring.grpc.server.keepalive.timeout=20s
spring.grpc.server.keepalive.max-connection-idle=0
spring.grpc.server.keepalive.max-connection-age=0

# Standard grpc_health_v1 health service (on by default).
spring.grpc.server.health.enabled=true

# Transport TLS: enable and point at a PEM cert/key pair.
spring.grpc.server.tls.enabled=false
spring.grpc.server.tls.cert-file=
spring.grpc.server.tls.key-file=
```

### 3. Register your service

```go
gs.Provide(&Controller{})
gs.Provide(func(c *Controller) StarterGRPCServer.ServiceRegister {
    return func(svr *grpc.Server) {
        proto.RegisterEchoServiceServer(svr, c)
    }
})
```

## Core Features

**Panic recovery** — a `Recover` interceptor is always installed innermost: a
handler panic is converted to `codes.Internal` and reported through the
shared panic chain (structured log via `go-spring.org/log`), instead of
crashing the whole process — grpc-go recovers handler panics nowhere by
itself. Placed innermost, the converted error flows back through
tracing/metrics/resilience and is fully observed.

The [example](example/main.go) demonstrates three core gRPC building blocks,
each asserted end-to-end by `runTest`:

1. **Unary Echo call** — the client invokes `EchoService.Echo` and receives
   the same message back, verifying the standard unary request/response path.
2. **Server-side unary interceptor (middleware)** — `LoggingInterceptor` is a
   real `grpc.UnaryServerInterceptor` that logs the invoked method and reads
   the incoming `x-app` metadata key. It is wired into the service via an
   `interceptedEchoServer` wrapper (for per-service composition; the starter also exposes
   app interceptors can also be provided as beans — injected into the server constructor
   as collections and installed outermost of the built-in chain via `grpc.ChainUnaryInterceptor`). The client sends `x-app=go-spring` via
   `metadata.NewOutgoingContext` and the call still succeeds, proving the
   interceptor ran without breaking the RPC.
3. **Response header via `grpc.SetHeader`** — the handler attaches
   `x-handler=echo` to the response headers. The client passes
   `grpc.Header(&md)` as a call option and asserts the header round-tripped.

## Observability

* **Access log** — one line per call, always installed: the `observer.tracing.enabled` /
  `observer.metrics.enabled` switches do not cover it (the RPC family requires every
  backend to have one). Tag `_app_grpc_access` (`log.RegisterAppTag("grpc", "access")`);
  fields `rpc.system` (`grpc`), `rpc.method`, `status` (`ok`|`error`),
  `rpc.grpc.status_code`, `duration_ms`, plus `error` on failure.
* **Tracing & metrics** — on by default, riding the OTel globals `starter-otel` installs;
  silent no-ops without it. Spans are named after the full method; the duration/count
  metrics carry `rpc.system`, `rpc.method`, `status` and `rpc.grpc.status_code`.
  See [USAGE §4.2](USAGE.md#42-metrics-names--attributes-metricsgo-meter-go-springorgstarter-grpc)
  for the instrument list.

## Notes

- The starter listens on `${spring.grpc.server.addr}` — no default; setting that key is what registers the
  server bean (there is no `enabled` key).
- Only a `ServiceRegister` bean is required to activate the server.
