# kitex — protobuf (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [Kitex](https://www.cloudwego.io/docs/kitex/) `EchoService` example generated
from a **protobuf** IDL and refactored to boot and be configured the Go-Spring
way: `gs.Run()` drives the lifecycle, the starter registers the Kitex server
as a `gs.Server` bean, the application's `RegisterFunc` binds its handler
(`OptionsFunc` installs the etcd registry), and the bind address comes from
`conf/app.properties` instead of hard-coded `main()` wiring.

Because the service is defined in protobuf, one provider serves **both**
protobuf transports on the same port at once:

- **KitexProtobuf** — Kitex's own protobuf payload over TTHeader (the default).
- **gRPC** — protobuf over HTTP/2.

The server sniffs each incoming connection and dispatches accordingly, so
there is nothing protocol-specific to configure on the provider; the consumer
picks the wire protocol per call via `client.WithTransportProtocol`. This is
the companion to the Thrift variant in [`../thrift`](../thrift).

It wires in an **etcd registry** (via
`github.com/kitex-contrib/registry-etcd`) for real **service registration &
discovery**: on startup the provider registers the `echo` service into etcd;
the consumer never learns the provider's host:port and instead resolves a live
address from the same etcd.

This is a runnable example, **not** a reusable starter module. The server
lifecycle lives in the reusable
[`starter-kitex`](../../../starter/starter-kitex) starter: it registers one
`gs.Server` bean from `${spring.kitex}`, and this application provides the
`RegisterFunc` that binds its service plus the `OptionsFunc` that installs the
etcd registry natively through `server.WithRegistry` (`provider/handler.go`).

## Topology

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ service: echo                            │ resolve provider addr
  │ → <host>:8888                            │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀── KitexProtobuf ──────│  consumer  │
│ gs.Run()   │◀────── gRPC ───────────│ one-shot   │
│ :8888      │──────────────────────▶│ assert+exit│
└────────────┘       echo message     └────────────┘
```

## Layout

```
contrib/kitex/protobuf/
├── idl/echo.proto           # protobuf IDL
├── idl/echo/...          # Kitex-generated code (DO NOT EDIT)
├── idl/kitex_info.yaml      # metadata for re-generation
├── idl/gen-code.sh          # regenerates idl/echo/ from the IDL
├── provider/handler.go      # EchoServiceImpl; the RegisterFunc/OptionsFunc for the starter-kitex gs.Server, sets the etcd registry
├── provider/main.go         # gs.Run(); long-lived, registers into etcd
├── consumer/main.go         # discovers via etcd, calls once over each transport, asserts, exits
├── conf/app.properties      # provider configuration (${spring.kitex})
├── docker-compose.yml       # local etcd
└── scripts/smoke-test.sh    # smoke test: bring up etcd+provider, run consumer, tear down
```

## How it was generated

```bash
# tool (once)
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest

# scaffold from the IDL (or just run ./idl/gen-code.sh)
kitex -module go-spring.org/kitex/protobuf -service echo idl/echo.proto
```

The scaffold produces `idl/echo/`, a bare `handler.go`, and a `main.go` that
calls `svr.Run()` directly. `idl/echo/` is shared by both the provider and the
consumer, and it already supports both KitexProtobuf and gRPC — the transport
is a runtime choice, not a codegen one. Re-running `./idl/gen-code.sh` regenerates
`idl/echo/` without touching the refactored provider/consumer code.

## Choosing the transport

The provider is transport-agnostic. On the consumer side:

```go
// KitexProtobuf (default): no transport option.
cli, _ := echoservice.NewClient("echo", client.WithResolver(r))

// gRPC: add WithTransportProtocol.
cli, _ := echoservice.NewClient("echo",
    client.WithResolver(r),
    client.WithTransportProtocol(transport.GRPC))
```

`consumer/main.go` calls the discovered provider once over each transport and
asserts both, proving the single provider speaks both protocols.

## Configuration

```properties
# Disable the built-in HTTP server; the provider exposes only Kitex.
spring.http.server.enabled=false

# Kitex bind address; read from the ${spring.kitex} prefix. Required:
# the server bean is gated on it. This one port serves both KitexProtobuf and gRPC.
spring.kitex.addr=:8888

# Service name registered into etcd; consumer resolves by the same name.
spring.kitex.name=echo

# No compatible-unary-middleware here: the protobuf codegen omits it, matching
# the component's default.

# etcd registry address; read by the provider's OptionsFunc and passed to
# Kitex's server.WithRegistry. Matches docker-compose.yml. Leave empty for a
# plain server clients dial directly.
spring.kitex.provider.registry.etcd=127.0.0.1:2379
```

## Observability (log / trace / metric)

`starter-kitex` ships no tracing, metrics or klog bridge: the server it builds
is bare, and this example no longer configures the three pillars (the former
`spring.kitex.api.tracing.*` / `spring.kitex.api.metrics.*` keys are
gone). An application that means them appends the kitex-contrib suites to the
`server.Option` values its `OptionsFunc` adds on top of `Config.ServerOptions()`, for
example `server.WithSuite(tracing.NewServerSuite(...))` from `obs-opentelemetry`.

The only sink kept is go-spring's root `FileLogger`: the application's own
go-spring log lines are written as JSON to `logs/provider.log` (create the
`logs/` directory first; `scripts/smoke-test.sh` does). Kitex's `klog` keeps
its default stderr logger. `docker-compose.yml` still carries the Jaeger,
Prometheus, Loki and Promtail services for an application that wires the
suites in; nothing is exported to them by this example as shipped.

## Run

Bring up the registry first (and create the log directory the root
`FileLogger` writes to):

```bash
docker compose up -d      # or docker-compose up -d
mkdir -p logs
```

Terminal A — start the provider (long-lived, registers into etcd):

```bash
go run ./provider
```

Terminal B — start the consumer (discovers via etcd and calls over both transports):

```bash
go run ./consumer
```

Expected consumer output:

```
[KitexProtobuf] response from discovered provider: Hello, Kitex!
[gRPC] response from discovered provider: Hello, Kitex!
```

Or run the one-shot smoke test (brings up etcd + provider, runs the consumer,
tears everything down):

```bash
bash scripts/smoke-test.sh
```
