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

This example lives under [`starter-dubbo`](../../README.md) next to the other
runnable examples. The discovery examples (etcd / nacos / polaris / zookeeper)
share the same application shape; only the registry in `provider/conf/dubbogo.yaml`
and `consumer/main.go` and the application name in `conf/app.properties` differ.

## Verification

Same round-trip as the etcd example, through Polaris: the consumer resolves the
provider address from the registry and the asserted reply proves discovery,
not a hard-coded endpoint.

## Configuration note

Polaris has no metadata-report backend, so the service-discovery registry
protocol cannot register the interface -> application mapping. Both sides
therefore use the **interface registry mode**: the provider sets
`registry-type: interface` in `provider/conf/dubbogo.yaml`, and the consumer
adds `registry.WithRegisterInterface()`. Without both, startup fails with
`can not registering mapping to remote cause no metadata report instance found`.

## Layout

```
examples/discovery-polaris/
├── idl/
│   ├── greet.proto             # protobuf IDL
│   ├── gen.sh                  # regenerates idl/proto/*.go from the IDL
│   └── proto/
│       ├── greet.pb.go             # protoc-generated messages (DO NOT EDIT)
│       └── greet.triple.go         # Triple-generated stubs (DO NOT EDIT)
├── provider/handler.go      # GreetProvider + Server bean (service registration; registry comes from conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(); long-lived, registers into Polaris
├── provider/conf/app.properties  # provider config (listen address + native config file)
├── provider/conf/dubbogo.yaml    # application name + Polaris registry
├── consumer/main.go         # gs-wired consumer: starter's client + one reference bean; asserts, exits
├── consumer/conf/app.properties  # consumer config (HTTP server off + native config file)
├── consumer/conf/dubbogo.yaml    # application name + Polaris registry + consumer defaults
├── docker-compose.yml       # local Polaris (standalone)
└── scripts/smoke-test.sh    # smoke test: up polaris+provider, run consumer, tear down
```

## The discovery configuration

The registry is a dubbo-go native block, the same shape on both sides: each
process points `spring.dubbo.global.config-file` at its own `dubbogo.yaml`.
Switching to another discovery center is just that block.

```yaml
dubbo:
  registries:
    polaris:
      protocol: polaris
      address: 127.0.0.1:8091
      registry-type: interface
```

The consumer no longer builds a client by hand. The starter creates one
`*client.Client` on the shared instance, and `consumer/main.go` only turns it
into the reference bean:

```go
gs.Provide(greet.NewGreetService)   // *client.Client is autowired; Dial runs once
```

`consumer/conf/dubbogo.yaml` also carries the `consumer:` defaults
(`protocol`, `request-timeout`) that apply to every reference on that client.
The consumer resolves `greet.GreetService` — the interface name baked into the
Triple stub — from the same discovery center; no address is configured.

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
