# Nacos discovery (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

Service registration & discovery through **Nacos**, using a
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/)
`GreetService` over the **Triple** protocol (protobuf-over-HTTP/2, gRPC
wire-compatible). On startup the provider registers `greet.GreetService` into
Nacos; the consumer resolves a live provider address from that same Nacos
instead of dialing a hard-coded `host:port`.

Nacos is both a discovery center **and** a config center; after running the example you
can browse the registered instance in its built-in console at
<http://127.0.0.1:8848/nacos> (default login `nacos`/`nacos`).

This is one of five sibling examples under [`..`](..) — see the top-level
[README](../README.md) for the discovery overview. The four dubbo-go examples
(etcd / nacos / zookeeper / polaris) share the same application shape; only the
registry option in `provider/handler.go` and `consumer/main.go` and the
application name in `conf/app.properties` differ.

## Layout

```
nacos/
├── idl/greet.proto          # protobuf IDL
├── idl/greet.pb.go          # protoc-generated messages (DO NOT EDIT)
├── idl/greet.triple.go      # Triple-generated stubs (DO NOT EDIT)
├── idl/gen-code.sh          # regenerates idl/*.go from the IDL
├── provider/handler.go      # GreetProvider + the Driver bean (starter-dubbo server + native registry instance option)
├── provider/main.go         # gs.Run(); long-lived, registers into Nacos
├── provider/conf/app.properties  # provider config (listen address + application name; registry is a code option)
├── consumer/main.go         # builds its own dubbo-go client, discovers via Nacos, calls, asserts, exits
├── consumer/conf/app.properties  # consumer config (HTTP server off; registry and protocol are code options)
├── docker-compose.yml       # local Nacos (standalone)
└── scripts/smoke-test.sh    # smoke test: up nacos+provider, run consumer, tear down
```

## The discovery configuration

The registry is a dubbo-go native option, the same one on both sides: the
provider appends it in its `Driver`'s `CreateServer` (via `Config.InstanceOptions()`), the consumer to its own
`dubbo.NewInstance`. Switching to another discovery center is just this call.

```go
registry.WithNacos(), registry.WithAddress("127.0.0.1:8848")
```

`conf/app.properties` only carries what Go-Spring needs: the listen address and
the dubbo application name (`spring.dubbo.api.addr` / `spring.dubbo.api.name`,
the same name the consumer passes to `dubbo.WithName`). The consumer resolves
`greet.GreetService` — the interface name baked into the Triple stub — from the
same discovery center.

## Run

```bash
docker compose up -d          # or docker-compose up -d
go run ./provider &           # long-lived, registers into Nacos
go run ./consumer             # discovers via Nacos and calls
```

Expected consumer output:

```
Response from discovered provider: Hello, Dubbo-Go!
```

Or the one-shot smoke test:

```bash
bash scripts/smoke-test.sh
```
