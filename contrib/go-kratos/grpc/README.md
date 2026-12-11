# go-kratos — gRPC (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [go-kratos](https://github.com/go-kratos/kratos) `Greeter` example driven the
Go-Spring way: `gs.Run()` owns the lifecycle, the starter registers the
kratos gRPC transport server as a `gs.Server` bean and the application's
`Driver` binds its handler. The server lifecycle lives in the reusable
[`starter-kratos/grpc`](../../../starter/starter-kratos) starter, which
registers one `gs.Server` bean per configured instance instead of hand-wiring
it in `main()`: this application provides the `Driver` bean for it
(`provider/handler.go`), which builds the transport server from
`Config.ServerOptions()`, binds its service and installs the etcd registrar
natively as `kratos.Option` values on its `kratos.App`.

The provider registers itself into an **etcd registry** on startup; the
consumer never learns the provider's host:port and instead resolves a live
address from the same etcd via `discovery:///<name>` and dials over gRPC.

This is a runnable example, **not** a reusable starter module. The HTTP and
WebSocket halves of the same `Greeter` service live next door in
[`../http`](../http) and [`../ws`](../ws) — each an independent module wiring
its own kratos transport, so importing one never pulls the others' deps.

## Topology

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │  kratos-grpc └──────────────┘ kratos-grpc │
  │  (name)                        (name)     │ resolve provider addr
  │                                           │
┌─┴───────────┐        gRPC :9000        ┌────┴────────┐
│  provider   │◀─────────────────────────│  consumer   │
│ gs.Run()    │      SayHello("Kratos")  │ gs.Run()    │
└─────────────┘                          └─────────────┘
```

## Layout

```
grpc/
├── provider/            gs.Run() + the Driver bean for the starter's server (handler.go)
│   └── conf/app.properties
├── consumer/            etcd-discovery gRPC client
│   └── conf/app.properties
├── idl/helloworld/v1/   proto + generated stubs (gen-code.sh regenerates)
├── docker-compose.yml   etcd only
└── scripts/smoke-test.sh
```

## Run

```bash
# 1. Start etcd.
docker compose up -d

# 2. Start the provider (registers kratos-grpc into etcd, serves gRPC :9000).
go run ./provider

# 3. In another shell, run the consumer (discovers + calls over gRPC).
go run ./consumer
# → Response from discovered provider (gRPC): Hello Kratos
```

Or run the whole loop end-to-end:

```bash
./scripts/smoke-test.sh
```

## Configuration

The kratos gRPC server binds from `${spring.kratos-grpc}` (see
`provider/conf/app.properties`):

| Key | Default | Meaning |
| --- | --- | --- |
| `spring.kratos-grpc.<name>.name` | `kratos-grpc` | service name published into etcd |
| `spring.kratos-grpc.<name>.addr` | `0.0.0.0:9000` | gRPC listen address (required; gates the server bean) |
| `spring.kratos-grpc.<name>.timeout` | `1s` | transport per-request timeout |
| `kratos.provider.registry.etcd` | `127.0.0.1:2379` | etcd endpoint injected into the provider's `Driver` and passed to `kratos.Registrar`; empty = direct-connect, no registration |

The etcd registrar is likewise the application's: the `Driver` in `handler.go`
injects `kratos.provider.registry.etcd`, builds
`kratos.Registrar(etcd.New(cli))` and passes it as a `kratos.Option` to its
`kratos.App`.

Observability (tracing/metrics) is not wired: `starter-kratos/grpc` installs
no middleware, and this lean example passes no `kratos.Middleware` option.
`starter-otel`'s `tracing.Server()` can be added the same way when an
application means it.
