# go-zero — WebSocket (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [go-zero](https://go-zero.dev) `Greet` example served over **WebSocket**,
booted and configured the Go-Spring way: `gs.Run()` drives the lifecycle,
the business logic is an IoC bean, and the bind address comes from
`conf/app.properties` instead of hard-coded `main()` wiring.

This is the third protocol under `contrib/go-zero/`, alongside
[`../greet-api`](../greet-api) (HTTP) and [`../greet-rpc`](../greet-rpc)
(zRPC/gRPC). WebSocket is worth its own example because it is the only
non-HTTP server paradigm that go-zero exposes on top of `rest.Server` — and
it forces a shape (long-lived connection, per-frame loop) that the .api
DSL cannot describe.

Two consequences follow, both intentional:

- **No etcd, no service discovery.** WS rides on `rest.Server`, exactly like
  `greet-api`. go-zero's registry story lives only in the zRPC layer, so the
  consumer dials a fixed `host:port`.
- **No goctl-generated files.** goctl's `.api` DSL only understands
  request/response HTTP endpoints; there is no way to declare a WS route or
  a WS frame type in it. Everything here is hand-written: the frame types
  live in `idl/greet.go` and the upgrade loop + `GreetLogic` bean live in
  `provider/handler.go`. `idl/gen-code.sh` is a documented no-op that
  exists only to keep the entry point shape consistent with the two sibling
  projects.

This is a runnable example, **not** a reusable starter module. The
`rest.Server` → `gs.Server` adapter is not inlined here; it lives in the
reusable [`starter-go-zero/rest`](../../../starter/starter-go-zero) starter
(the very same one `greet-api` uses), which registers one `gs.Server` bean
per configured instance. This application provides the `Driver` bean for it
(`provider/handler.go`): it embeds `DefaultDriver` and attaches the
WebSocket route on `Server.REST()` inside `CreateServer`.

## Layout

```
contrib/go-zero/greet-ws/
├── idl/gen-code.sh                     # documented no-op (WS has no IDL in go-zero)
├── idl/greet.go                        # hand-written; WS frame payloads (JSON), the "IDL"
├── provider/handler.go                 # hand-written; the Driver bean for the starter's gs.Server, WS upgrade loop, GreetLogic bean
├── provider/main.go                    # gs.Run(); long-lived process
├── consumer/main.go                    # WS dialer, asserts on echo, exits
├── conf/app.properties                 # provider configuration (${spring.go-zero-rest})
├── docker-compose.yml                  # observability backends (prometheus/jaeger/loki/promtail)
├── docker/                             # prometheus.yml + promtail-config.yml
└── scripts/smoke-test.sh               # smoke test: build+run provider, run consumer, assert, tear down
```

## Why WebSocket differs from `greet-api` / `greet-rpc`

| Concern         | `greet-api` (.api HTTP)                        | `greet-rpc` (zRPC/gRPC)                     | `greet-ws` (this)                                                          |
| --------------- | ---------------------------------------------- | ------------------------------------------- | -------------------------------------------------------------------------- |
| Server type     | `rest.Server`                                  | `zrpc.RpcServer`                            | `rest.Server` (same as greet-api)                                          |
| IDL / codegen   | `greet.api` + `goctl api go`                   | `greet.proto` + `goctl rpc protoc`          | none — WS has no IDL in go-zero                                            |
| Transport shape | one HTTP request → one response, connection may pool | one gRPC call → one response, HTTP/2 multiplex | one TCP conn upgraded, N frames in each direction until close             |
| Handler shape   | parse → call logic → render JSON               | proto-generated method                      | upgrade → for-loop over `conn.ReadMessage`, dispatch each frame            |
| Discovery       | none (rest.Server has no registry)             | etcd via zRPC's `EtcdConf`                  | none (WS inherits rest.Server's lack of registry)                          |
| Consumer        | `http.Post` + JSON decode                      | zRPC client, resolver `etcd://…`            | `websocket.Dialer.Dial` + one frame exchange                               |
| Startup         | the starter registers one `gs.Server` bean per instance; `gs.Run()` drives Run/Stop | the starter registers one `gs.Server` bean per instance; `gs.Run()` drives Run/Stop | identical to greet-api — same starter, same `Driver` shape |

The adapter code lives in `starter-go-zero/rest` and is therefore shared
verbatim with `greet-api`: WebSocket is *served* by the same `rest.Server`
binary; the only thing that changes is what the route mounted by the example's
`Driver` does inside the request — call `httpx.OkJsonCtx` (HTTP) or upgrade to WS.

## Configuration

```properties
# Disable the Go-Spring built-in HTTP server; the provider exposes only the
# go-zero rest.Server bound below.
spring.http.server.enabled=false

# go-zero rest.Server settings; read by starter-go-zero/rest via the
# ${spring.go-zero-rest} prefix. Addr is required: the server bean is
# gated on it. Port 8890 (rather than greet-api's 8888) so the two examples
# can run side by side without colliding.
spring.go-zero-rest.api.name=greet-ws
spring.go-zero-rest.api.addr=0.0.0.0:8890
```

## Observability

`starter-go-zero/rest` ships no observability and no logx bridge: it builds a
bare `rest.Server`, and this example no longer configures the three pillars
(the former `spring.go-zero-rest.{tracing,metrics,log}.*` keys are
gone). go-zero still wires them natively inside `rest.MustNewServer` via
`service.ServiceConf.SetUp()` — an application that means them fills the
`rest.RestConf` (`Telemetry`, `DevServer`, `Log`) in its own `Driver`; nothing
is written here.

The only sink kept is go-spring's root `FileLogger`: the application's own
go-spring log lines are written as JSON to `logs/provider.log` (create the
`logs/` directory first; `scripts/smoke-test.sh` does). go-zero's logx keeps
its default console writer. `docker-compose.yml` still carries the Jaeger,
Prometheus, Loki and Promtail services for an application that fills the
`RestConf` in; nothing is exported to them by this example as shipped, and the
smoke test no longer asserts on `/metrics`.

## Run

Terminal A — start the provider (long-lived; create `logs/` first, the root
`FileLogger` writes there):

```bash
mkdir -p logs
go run ./provider
```

Terminal B — start the consumer (WS dial, one frame, self-asserts):

```bash
go run ./consumer
```

Expected consumer output:

```
Response from provider: Hello, go-zero!
```

Or run the one-shot smoke test (starts the provider, runs the consumer, tears
it down):

```bash
bash scripts/smoke-test.sh
```

## About `idl/gen-code.sh`

`idl/gen-code.sh` is intentionally a no-op — it prints a note and exits. WebSocket
cannot be described in go-zero's `.api` DSL, so `goctl api go` has nothing to
say about the route or the frame types. Compare `../greet-api/idl/gen-code.sh` (drives
`goctl api go`) and `../greet-rpc/idl/gen-code.sh` (drives `goctl rpc protoc`). To
change a WS field or add a route, edit `idl/greet.go` and
`provider/handler.go` directly.
