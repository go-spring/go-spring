# go-zero — zRPC/gRPC (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [go-zero](https://go-zero.dev) `Greet` example whose stubs come from a
**protobuf** IDL via `goctl rpc protoc`, then refactored to boot and be
configured the Go-Spring way: `gs.Run()` drives the lifecycle, the handler is
an IoC bean, and the bind address comes from `conf/app.properties` instead of
hard-coded `main()` wiring.

The service runs on **zRPC** — go-zero's gRPC layer — and wires in an **etcd
registry** for real **service registration & discovery**: on startup the
provider registers the `greet.rpc` key into etcd; the consumer never learns
the provider's host:port and instead resolves a live address from the same
etcd.

This is the RPC half of the go-zero examples. The HTTP/REST half — same
`Greet` service, but generated from a `.api` file with `goctl api go` — lives
next door in [`../greet-api`](../greet-api).

This is a runnable example, **not** a reusable starter module. The
`zrpc.RpcServer` → `gs.Server` adapter is not inlined here; it lives in the
reusable [`starter-go-zero/zrpc`](../../../starter/starter-go-zero) starter,
which registers one `gs.Server` bean per configured instance. This application
provides the `Driver` bean for it (`provider/handler.go`): zrpc has no
registration handle, so the Driver builds the server itself with
`zrpc.MustNewServer(c.RpcServerConf(), register)`, sets `conf.Etcd` to
publish into etcd and binds its service in `register`.

## Topology

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │  greet.rpc  └──────────────┘  greet.rpc  │
  │             (key)              (key)     │ resolve provider addr
  │ → grpc://<host>:8081                     │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀───────── RPC ─────────│  consumer  │
│ gs.Run()   │      Greet(name)       │ one-shot   │
│ :8081      │──────────────────────▶│ assert+exit│
└────────────┘       echo name        └────────────┘
```

## Layout

```
contrib/go-zero/greet-rpc/
├── idl/greet.proto         # Protobuf IDL
├── idl/gen-code.sh         # regenerates idl/ stubs from idl/greet.proto via goctl
├── idl/greet.pb.go         # protoc-generated messages (DO NOT EDIT)
├── idl/greet_grpc.pb.go    # protoc-generated gRPC stubs (DO NOT EDIT)
├── provider/handler.go     # the Driver bean for the starter's gs.Server, publishes into etcd, binds GreetProvider
├── provider/main.go        # gs.Run(); long-lived, registers into etcd
├── consumer/main.go        # discovers the provider via etcd, calls it and asserts, then exits
├── conf/app.properties     # provider configuration (${spring.go-zero-zrpc})
├── docker-compose.yml      # etcd + observability backends (prometheus/jaeger/loki/promtail)
├── docker/                 # prometheus.yml + promtail-config.yml
└── scripts/smoke-test.sh   # smoke test: bring up etcd+provider, run consumer, assert, tear down
```

## How it was generated

```bash
# tools (once)
go install github.com/zeromicro/go-zero/tools/goctl@latest
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# scaffold idl/ stubs from the IDL (or just run ./idl/gen-code.sh)
goctl rpc protoc idl/greet.proto --go_out=./idl --go-grpc_out=./idl --zrpc_out=<tmp>
```

`goctl rpc protoc` normally wants to scaffold an `etc/*.yaml` +
`internal/{config,logic,server,svc}` tree under `--zrpc_out`. That tree is
what a stock go-zero project would use for lifecycle and config; here we
throw it away and keep only the `idl/` stubs — Go-Spring owns the lifecycle
and configuration. `idl/gen-code.sh` points `--zrpc_out` at a `mktemp -d` directory
and deletes it, so re-running never touches the hand-written
provider/consumer.

## The refactor: native go-zero → Go-Spring + registry

| Concern         | Stock go-zero zRPC scaffold                | Go-Spring version (zRPC + etcd)                                                     |
| --------------- | ------------------------------------------ | ----------------------------------------------------------------------------------- |
| Startup         | `server.Start()` blocks in `main()`        | starter registers one `gs.Server` bean per instance; `gs.Run()` drives Run/Stop    |
| Handler wiring  | `server.RegisterGreetServer(srv, logic)`   | the app's `Driver` bean (`driver` key), which registers the service in `CreateServer`|
| Server enable   | always on                                  | one `gs.Server` bean per `spring.go-zero-zrpc.<name>` entry (`driver`, `addr`)    |
| Listen addr     | hard-coded YAML                            | `${spring.go-zero-zrpc.<name>.addr}` from `conf/app.properties`                   |
| Registration    | zrpc.RpcServerConf inline in main          | the app's `Driver` injects `gozero.provider.registry` and sets `conf.Etcd` when it is set |
| Shutdown        | process-owned                              | graceful shutdown by Go-Spring (SIGTERM → `Stop()`, deregisters from etcd)          |

The adapter in `starter-go-zero/zrpc` is the crux: `zrpc.RpcServer.Start()`
binds the listener, registers the provider into etcd, and then blocks
forever, so it runs in a goroutine started only after `sig.TriggerAndWait()`,
while `Run` parks on a done channel that `Stop()` closes to hand control back
to Go-Spring's shutdown.

## Configuration

```properties
# Disable the built-in HTTP server; the provider exposes only zRPC.
spring.http.server.enabled=false

# zRPC bind address; read by starter-go-zero/zrpc via the
# ${spring.go-zero-zrpc} prefix. Addr is required: the server bean is
# gated on it.
spring.go-zero-zrpc.api.name=greet-rpc
spring.go-zero-zrpc.api.addr=0.0.0.0:8081

# etcd registry address + key; injected into the provider's Driver and set as
# zrpc's native EtcdConf in its CreateServer. Matches
# docker-compose.yml. Leave the address empty for a plain direct-connect server.
gozero.provider.registry=127.0.0.1:2379
gozero.provider.key=greet.rpc
```

## Observability

`starter-go-zero/zrpc` ships no observability and no logx bridge: it builds a
bare `zrpc.RpcServer`, and this example no longer configures the three pillars
(the former `spring.go-zero-zrpc.{tracing,metrics,log}.*` keys are
gone). go-zero still wires them natively inside `zrpc.MustNewServer` via
`service.ServiceConf.SetUp()` — an application that means them fills the
`zrpc.RpcServerConf` (`Telemetry`, `DevServer`, `Log`) in its own `Driver`; nothing
is written here.

The only sink kept is go-spring's root `FileLogger`: the application's own
go-spring log lines are written as JSON to `logs/provider.log` (create the
`logs/` directory first; `scripts/smoke-test.sh` does). go-zero's logx keeps
its default console writer. `docker-compose.yml` still carries the Jaeger,
Prometheus, Loki and Promtail services for an application that fills the
`RpcServerConf` in; nothing is exported to them by this example as shipped, and the
smoke test no longer asserts on `/metrics`.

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
Response from discovered provider: Hello, go-zero!
```

Or run the one-shot smoke test (brings up etcd + provider, runs the consumer,
tears everything down):

```bash
bash scripts/smoke-test.sh
```
