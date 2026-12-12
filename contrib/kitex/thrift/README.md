# kitex (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [Kitex](https://www.cloudwego.io/docs/kitex/) `EchoService` example that
starts from the scaffold `kitex` generates and is then refactored to boot and
be configured the Go-Spring way: `gs.Run()` drives the lifecycle, the
starter registers the Kitex server as a `gs.Server` bean, the application's
`RegisterFunc` binds its handler (`OptionsFunc` installs the etcd registry),
and the bind address comes from `conf/app.properties` instead of hard-coded
`main()` wiring.

It uses Kitex's default TTHeader/Thrift transport and wires in an **etcd
registry** (via `github.com/kitex-contrib/registry-etcd`) for real **service
registration & discovery**: on startup the provider registers the `echo`
service into etcd; the consumer never learns the provider's host:port and
instead resolves a live address from the same etcd. This is what a real Kitex
microservice looks like — not the earlier registry-less direct connection.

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
│  provider  │◀───────── RPC ─────────│  consumer  │
│ gs.Run()   │      Echo(message)     │ one-shot   │
│ :8888      │──────────────────────▶│ assert+exit│
└────────────┘       echo message     └────────────┘
```

## Layout

```
contrib/kitex/thrift/
├── idl/echo.thrift          # Thrift IDL
├── idl/echo/...          # Kitex-generated code (DO NOT EDIT)
├── idl/kitex_info.yaml      # metadata for re-generation
├── idl/gen-code.sh          # regenerates idl/echo/ from the IDL
├── provider/handler.go      # EchoServiceImpl; the RegisterFunc/OptionsFunc for the starter-kitex gs.Server, sets the etcd registry
├── provider/main.go         # gs.Run(); long-lived, registers into etcd
├── consumer/main.go         # discovers the provider via etcd, calls it and asserts, then exits
├── conf/app.properties      # provider configuration (${spring.kitex})
├── docker-compose.yml       # local etcd
└── scripts/smoke-test.sh    # smoke test: bring up etcd+provider, run consumer, tear down
```

## How it was generated

```bash
# tools (once)
go install github.com/cloudwego/thriftgo@latest
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest

# scaffold from the IDL (or just run ./idl/gen-code.sh)
kitex -module go-spring.org/kitex/thrift -service echo idl/echo.thrift
```

The scaffold produces `idl/echo/`, a bare `handler.go`, and a `main.go` that
calls `svr.Run()` directly. `idl/echo/` is shared by both the provider and
the consumer. Re-running `./idl/gen-code.sh` regenerates `idl/echo/` without touching
the refactored provider/consumer code.

> This is the **Thrift** protocol variant. For the protobuf-based transports
> (KitexProtobuf and gRPC), see the sibling [`../protobuf`](../protobuf) example.

## The refactor: native Kitex → Go-Spring + registry

| Concern         | Kitex scaffold                          | Go-Spring version                                                                    |
| --------------- | --------------------------------------- | ------------------------------------------------------------------------------------ |
| Startup         | `svr.Run()` blocks in `main()`          | starter registers one `gs.Server` bean; `gs.Run()` drives Run/Stop                    |
| Handler wiring  | `new(EchoServiceImpl)` passed manually  | the app's `RegisterFunc` bean, which registers the service on the native server       |
| Server enable   | always on                               | one `gs.Server` bean for `spring.kitex`, gated by `RegisterFunc`                      |
| Address         | hard-coded default                      | `${spring.kitex.addr}` from `conf/app.properties`                                     |
| Registration    | none (direct)                           | the app's `OptionsFunc` injects `spring.kitex.provider.registry.etcd` and adds `server.WithRegistry(etcd.NewEtcdRegistry(...))` |
| Discovery       | consumer `client.WithHostPorts(":8888")`| consumer `client.WithResolver(etcd.NewEtcdResolver(...))`, resolves by service name  |
| Shutdown        | process-owned                           | graceful shutdown by Go-Spring (SIGTERM → `Stop()`, deregisters from etcd)           |

The adapter now lives in `starter-kitex`, not this example: Kitex's
`server.Run()` binds the listener, registers the provider into etcd, and then
blocks forever, so the component runs it in a goroutine started only after
`sig.TriggerAndWait()`, while `Run` parks on a done channel that `Stop()`
closes to hand control back to Go-Spring's shutdown.

The consumer only supplies the etcd address, never the provider's: it passes
the service name (`echo`) that the provider registered under, and Kitex uses
it to find a live provider in etcd and call it.

## Choosing a registry

This example standardizes on **etcd** for easy cross-comparison with the other
contrib examples. The [kitex-contrib](https://github.com/kitex-contrib) org
also ships adapters for **Nacos**, **Consul**, **ZooKeeper**:
swap `registry-etcd` for the corresponding `registry-nacos` /
`registry-consul` / `registry-zookeeper` module and use
its `NewXxxRegistry` / `NewXxxResolver` in place of `etcd.NewEtcdRegistry` /
`etcd.NewEtcdResolver`. With Nacos you can also inspect the registered
services directly in its built-in `:8848/nacos` console.

## Configuration

```properties
# Disable the built-in HTTP server; the provider exposes only Kitex.
spring.http.server.enabled=false

# Kitex bind address; read from the ${spring.kitex} prefix. Required:
# the server bean is gated on it.
spring.kitex.addr=:8888

# Service name registered into etcd; consumer resolves by the same name.
spring.kitex.name=echo

# Append server.WithCompatibleMiddlewareForUnary, which thrift codegen adds in
# its generated NewServer.
spring.kitex.compatible-unary-middleware=true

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

Terminal B — start the consumer (discovers via etcd and calls):

```bash
go run ./consumer
```

Expected consumer output:

```
Response from discovered provider: Hello, Kitex!
```

Or run the one-shot smoke test (brings up etcd + provider, runs the consumer,
tears everything down):

```bash
bash scripts/smoke-test.sh
```
