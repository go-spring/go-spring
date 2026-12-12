# Polaris discovery example (starter-dubbo)

[English](README.md) | [中文](README_CN.md)

Service registration & discovery through **Polaris**, using a
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/)
`GreetService` over the **Triple** protocol (protobuf-over-HTTP/2, gRPC
wire-compatible). On startup the provider registers `greet.GreetService` into
Polaris; the consumer resolves a live provider address from that same Polaris
instead of dialing a hard-coded `host:port`.

[Polaris](https://polarismesh.cn/) is Tencent's open-source service-governance
platform — discovery plus routing, rate-limiting and circuit-breaking — with a
web console at <http://127.0.0.1:8090>. This example uses only its discovery
role; the richer governance features layer on the same registered instances.

This example lives under [`starter-dubbo`](../README.md) next to the other
runnable examples. The discovery examples (etcd / nacos / polaris / zookeeper)
share the same application shape; only the registry in `provider/conf/dubbogo.yaml`
and `consumer/main.go` and the application name in `conf/app.properties` differ.

## Configuration note

Polaris has no metadata-report backend, so the service-discovery registry
protocol cannot register the interface -> application mapping. Both sides
therefore use the **interface registry mode**: the provider sets
`registry-type: interface` in `provider/conf/dubbogo.yaml`, and the consumer
adds `registry.WithRegisterInterface()`. Without both, startup fails with
`can not registering mapping to remote cause no metadata report instance found`.

## Layout

```
example-discovery-polaris/
├── idl/greet.proto          # protobuf IDL
├── idl/greet.pb.go          # protoc-generated messages (DO NOT EDIT)
├── idl/greet.triple.go      # Triple-generated stubs (DO NOT EDIT)
├── idl/gen-code.sh          # regenerates idl/*.go from the IDL
├── provider/handler.go      # GreetProvider + RegisterFunc (service registration; registry comes from conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(); long-lived, registers into Polaris
├── provider/conf/app.properties  # provider config (listen address + application name; registry is a code option)
├── consumer/main.go         # builds its own dubbo-go client, discovers via Polaris, calls, asserts, exits
├── consumer/conf/app.properties  # consumer config (HTTP server off; registry and protocol are code options)
├── docker-compose.yml       # local Polaris (standalone)
└── scripts/smoke-test.sh    # smoke test: up polaris+provider, run consumer, tear down
```

## The discovery configuration

The registry is a dubbo-go native option, the same one on both sides: the
the provider declares it in its `dubbogo.yaml`, the consumer to its own
`dubbo.NewInstance`. Switching to another discovery center is just this call.

```go
registry.WithPolaris(), registry.WithAddress("127.0.0.1:8091")
```

`conf/app.properties` only carries what Go-Spring needs: the listen address and
the dubbo application name (`spring.dubbo.server.api.addr` / `spring.dubbo.global.name`,
the same name the consumer passes to `dubbo.WithName`). The consumer resolves
`greet.GreetService` — the interface name baked into the Triple stub — from the
same discovery center.

## Run

```bash
docker compose up -d          # or docker-compose up -d
go run ./provider &           # long-lived, registers into Polaris
go run ./consumer             # discovers via Polaris and calls
```

Expected consumer output:

```
Response from discovered provider: Hello, Dubbo-Go!
```

Or the one-shot smoke test:

```bash
bash scripts/smoke-test.sh
```
