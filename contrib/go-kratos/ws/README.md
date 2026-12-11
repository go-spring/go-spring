# go-kratos — WebSocket (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [go-kratos](https://github.com/go-kratos/kratos) `Greeter` example driven the
Go-Spring way: `gs.Run()` owns the lifecycle, the starter registers the
kratos WebSocket transport server as a `gs.Server` bean and the application's
`Driver` binds its handler. The server (via
[`github.com/tx7do/kratos-transport`](https://github.com/tx7do/kratos-transport),
pinned to v1.3.1) has its lifecycle in the reusable
[`starter-kratos/ws`](../../../starter/starter-kratos) starter, which
registers one `gs.Server` bean per configured instance instead of hand-wiring
it in `main()`: this application provides the `Driver` bean for it
(`provider/handler.go`), which builds the transport server from
`Config.ServerOptions()`, binds its message handlers and installs the etcd
registrar natively as `kratos.Option` values on its `kratos.App`.

Unlike the HTTP and gRPC halves, kratos-transport WebSocket carries
**application-defined framed messages, not proto RPCs**, and its client has
**no discovery hook**. So although the provider still registers into an
**etcd registry** on startup (proving the lifecycle end-to-end), the consumer
dials the `ws://` URL directly rather than resolving via `discovery:///<name>`.

This is a runnable example, **not** a reusable starter module. The HTTP and
gRPC halves of the same `Greeter` service live next door in
[`../http`](../http) and [`../grpc`](../grpc) — each an independent module
wiring its own kratos transport, so importing one never pulls the others'
deps.

## Topology

```
                ┌──────────────┐
   register     │     etcd     │
  ┌────────────▶│  :2379       │
  │  kratos-ws  └──────────────┘
  │  (name)
  │
┌─┴───────────┐        WS :9002          ┌─────────────┐
│  provider   │◀─────────────────────────│  consumer   │
│ gs.Run()    │      SayHello("Kratos")  │ gs.Run()    │
└─────────────┘   direct ws:// dial      └─────────────┘
```

## Layout

```
ws/
├── provider/            gs.Run() + the Driver bean for the starter's server (handler.go binds
│   │                    message-type 1 to a handler, not a proto RPC)
│   └── conf/app.properties
├── consumer/            direct-dial WebSocket client (no etcd discovery)
│   └── conf/app.properties
├── idl/helloworld/v1/   proto + generated stubs (gen-code.sh regenerates)
├── docker-compose.yml   etcd only
└── scripts/smoke-test.sh
```

Wire format: every frame is `<4-byte little-endian uint32 messageType><JSON
payload>` (PayloadTypeBinary). Server and client agree on message type `1`
out of band.

## Run

```bash
# 1. Start etcd.
docker compose up -d

# 2. Start the provider (registers kratos-ws into etcd, serves WS :9002).
go run ./provider

# 3. In another shell, run the consumer (dials ws://127.0.0.1:9002/ directly).
go run ./consumer
# → Response from discovered provider (WebSocket): Hello Kratos-WS
```

Or run the whole loop end-to-end:

```bash
./scripts/smoke-test.sh
```

## Configuration

The kratos WebSocket server binds from `${spring.kratos-ws}` (see
`provider/conf/app.properties`):

| Key | Default | Meaning |
| --- | --- | --- |
| `spring.kratos-ws.<name>.name` | `kratos-ws` | service name published into etcd |
| `spring.kratos-ws.<name>.addr` | `0.0.0.0:9002` | WebSocket listen address (required; gates the server bean) |
| `spring.kratos-ws.<name>.path` | `/` | WebSocket upgrade path |
| `kratos.provider.registry.etcd` | `127.0.0.1:2379` | etcd endpoint injected into the provider's `Driver` and passed to `kratos.Registrar`; empty = direct-connect, no registration |

The etcd registrar is likewise the application's: the `Driver` in `handler.go`
injects `kratos.provider.registry.etcd`, builds
`kratos.Registrar(etcd.New(cli))` and passes it as a `kratos.Option` to its
`kratos.App`.

Observability (tracing/metrics) for HTTP and gRPC is not wired by
`starter-kratos` (it installs no middleware). WebSocket is intentionally
**not** instrumented here: kratos-transport's WS server has no middleware
chain to hook, so this transport is a blind spot until an application-level
tracer is wired in.
